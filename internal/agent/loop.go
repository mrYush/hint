package agent

import (
	"context"
	"errors"

	"github.com/mrYush/hint/pkg/agentapi"
)

// RunTurn executes one user turn: it streams the provider, runs any tool
// calls the model requests, feeds the results back, and repeats until the
// model produces a final answer or a limit is hit.
//
// history must already contain the new user message (and a system prompt,
// if any). RunTurn copies the slice and never mutates the caller's.
//
// RunTurn never returns a synchronous error — the same shape as
// [internal/provider/router.Router.Stream] (WP0.3), so a client handles a
// turn's failure the same way regardless of which layer produced it. A
// failure arrives as EventError followed by a terminal EventTurnEnd on the
// returned channel; the caller reconstructs the resulting history, if it
// needs one, purely from the EventMessage/EventCompaction events observed
// on the stream. A stateful Agent that kept its own history across turns
// would be the start of a session — that belongs to WP0.7, not here.
func (a *Agent) RunTurn(ctx context.Context, history []agentapi.Message) <-chan agentapi.Event {
	out := make(chan agentapi.Event)
	go a.runTurn(ctx, history, out)
	return out
}

func (a *Agent) runTurn(ctx context.Context, history []agentapi.Message, out chan<- agentapi.Event) {
	defer close(out)

	messages := append([]agentapi.Message(nil), history...)
	out <- agentapi.Event{Kind: agentapi.EventTurnStart}

	var total agentapi.Usage
	var lastUsage usageBaseline

	for iter := 0; ; iter++ {
		select {
		case <-ctx.Done():
			endTurn(out, total, agentapi.FinishCanceled)
			return
		default:
		}

		if a.limits.MaxIterations >= 0 && iter >= a.limits.MaxIterations {
			out <- agentapi.Event{Kind: agentapi.EventError, Err: agentapi.NewError(
				agentapi.ErrTurnLimit, "reached %d iterations without a final answer", a.limits.MaxIterations)}
			out <- agentapi.Event{Kind: agentapi.EventTurnEnd, FinishReason: agentapi.FinishError}
			return
		}

		if changed := a.refreshPrefix(ctx, &messages, out); changed {
			// The prefix the last usage figure was measured with is gone:
			// estimate the whole request afresh rather than trust it.
			lastUsage = usageBaseline{}
		}

		// Estimate and send one catalog snapshot, including on reactive
		// retries. A subsequent logical round can refresh a changed schema.
		tools := a.schemas()
		toolTokens := a.estimateTools(tools)
		replay := len(tools) > 0 && a.limits.PreserveToolReasoning
		omit := agentapi.OmitsReasoning(a.provider, agentapi.ChatRequest{Messages: messages, Tools: tools})
		if a.limits.MaxContextTokens > 0 {
			visible := messages
			if omit {
				visible = dropThinking(messages)
			}
			input := a.occupancy(visible, toolTokens, lastUsage)
			if a.overflowing(input) {
				compacted, err := a.compact(ctx, messages, compactionBudget{
					toolTokens: toolTokens, baseline: lastUsage, replay: replay, omitReasoning: omit,
				}, out)
				switch {
				case err == nil:
					messages = compacted
				case ctx.Err() != nil || agentapi.KindOf(err) == agentapi.ErrCanceled:
					endTurn(out, total, agentapi.FinishCanceled)
					return
				case a.exceedsBudget(input):
					out <- agentapi.Event{Kind: agentapi.EventError, Err: toError(err)}
					endTurn(out, total, agentapi.FinishError)
					return
				case !replay:
					// Below the reserved limit a failed proactive summary
					// is advisory. Replay can simply have no eligible output.
					out <- agentapi.Event{Kind: agentapi.EventError, Err: agentapi.WrapError(
						agentapi.ErrUnknown, err, "proactive compaction")}
				}
			}
		}

		// One logical round allows one smaller retry before any visible
		// output. Only a successful round can reach runTools below.
		var res streamResult
		for attempt := 0; ; attempt++ {
			baseline := len(messages)
			var err error
			req := agentapi.ChatRequest{Messages: messages, Tools: tools}
			if replay && omit && a.limits.OutputReserveTokens > 0 && a.limits.MaxContextTokens > 0 {
				// A plain primary can omit traces that its fallback must replay.
				// Recompute the decision for each reduced retry snapshot.
				req.BlockReplayFallback = a.exceedsBudget(a.estimator.Estimate(messages) + toolTokens)
			}
			res, err = a.streamOnce(ctx, req, out)
			if err != nil {
				if agentapi.KindOf(err) == agentapi.ErrCanceled {
					endTurn(out, total, agentapi.FinishCanceled)
					return
				}
				out <- agentapi.Event{Kind: agentapi.EventError, Err: toError(err)}
				out <- agentapi.Event{Kind: agentapi.EventTurnEnd, FinishReason: agentapi.FinishError}
				return
			}
			total = total.Add(res.usage)
			if !res.overflow {
				lastUsage = usageBaseline{
					inputTokens: res.usage.InputTokens,
					messages:    baseline,
					toolTokens:  toolTokens,
				}
				// A fallback can require preservation even when the responding
				// route omits reasoning. Only count output sent back on that route.
				if replay && res.replayReasoning && res.usage.OutputTokens > 0 {
					lastUsage.replayOutput = res.usage.OutputTokens
				} else if !res.replayReasoning && res.usage.InputTokens > 0 && res.message.Thinking() != "" {
					lastUsage.inputTokens += a.estimator.Estimate(dropThinking([]agentapi.Message{res.message}))
					lastUsage.messages++
				}
				break
			}
			if attempt > 0 {
				out <- agentapi.Event{Kind: agentapi.EventError, Err: contextLimit("the provider rejected the reduced request")}
				endTurn(out, total, agentapi.FinishError)
				return
			}
			// A replay fallback can also refuse a request that passed our local estimate.
			fallbackRefused := replay && res.overflowProvider != "" && res.overflowProvider != a.provider.Name()
			compacted, cerr := a.compact(ctx, messages, compactionBudget{
				toolTokens: toolTokens, reactive: true, replay: replay, omitReasoning: omit && !fallbackRefused,
				baseline: usageBaseline{messages: lastUsage.messages, replayOutput: lastUsage.replayOutput},
			}, out)
			if cerr != nil {
				if agentapi.KindOf(cerr) == agentapi.ErrCanceled {
					endTurn(out, total, agentapi.FinishCanceled)
					return
				}
				out <- agentapi.Event{Kind: agentapi.EventError, Err: toError(cerr)}
				endTurn(out, total, agentapi.FinishError)
				return
			}
			messages = compacted
		}

		assistant := res.message
		messages = append(messages, assistant)
		out <- agentapi.Event{Kind: agentapi.EventMessage, Message: &assistant}

		if res.finish != agentapi.FinishToolCalls {
			endTurn(out, total, res.finish)
			return
		}

		results, abortErr, canceled := a.runTools(ctx, assistant.ToolCalls, out)
		for _, r := range results {
			m := r.Message()
			messages = append(messages, m)
			out <- agentapi.Event{Kind: agentapi.EventMessage, Message: &m}
		}

		if abortErr != nil {
			// runTools has already routed a context-caused failure into the
			// canceled path, so what is left is a genuine machinery error;
			// KindOf keeps a classified *agentapi.Error's kind instead of
			// flattening everything to ErrUnknown.
			out <- agentapi.Event{Kind: agentapi.EventError, Err: agentapi.WrapError(
				agentapi.KindOf(abortErr), abortErr, "tool machinery failed")}
			out <- agentapi.Event{Kind: agentapi.EventTurnEnd, FinishReason: agentapi.FinishError}
			return
		}
		if canceled {
			endTurn(out, total, agentapi.FinishCanceled)
			return
		}
	}
}

// refreshPrefix asks the Preamble, when there is one, for the system
// prefix of the next request and swaps it in for the run of leading system
// messages that belong to it. The run stops at the first
// [agentapi.Message.Summary]: a compaction summary sits right after the
// prefix but is history, not prompt, so rebuilding the prompt must leave
// it in place. It reports whether the prefix changed. A Preamble that
// fails is reported as a non-terminal EventError and the request keeps
// the prefix it has: a rule that did not load is a worse prompt, not a
// failed turn.
func (a *Agent) refreshPrefix(ctx context.Context, messages *[]agentapi.Message, out chan<- agentapi.Event) bool {
	if a.preamble == nil {
		return false
	}
	prefix, err := a.preamble.Prefix(ctx, *messages)
	if err != nil {
		out <- agentapi.Event{Kind: agentapi.EventError, Err: agentapi.WrapError(
			agentapi.ErrUnknown, err, "rebuilding the system prompt")}
		return false
	}
	n := 0
	for n < len(*messages) && (*messages)[n].Role == agentapi.RoleSystem && !(*messages)[n].Summary {
		n++
	}
	if samePrefix((*messages)[:n], prefix) {
		return false
	}
	*messages = append(append([]agentapi.Message(nil), prefix...), (*messages)[n:]...)
	return true
}

// samePrefix reports whether two system prefixes carry the same text.
func samePrefix(a, b []agentapi.Message) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Role != b[i].Role || a[i].Text() != b[i].Text() {
			return false
		}
	}
	return true
}

// usageBaseline binds reported input usage to the history and estimated
// catalog cost of the same request. Provider input usage already includes
// its tools; adding the entire catalog again would count them twice.
type usageBaseline struct {
	inputTokens int64
	messages    int
	toolTokens  int64
	// replayOutput is the measured cost of the assistant immediately after the prefix.
	replayOutput int64
}

// occupancy estimates the next request's input cost. Warm requests reuse
// reported usage plus estimates for appended messages and the catalog's
// cost change. That correction is approximate even when the provider's
// baseline was measured. Prefix replacement and compaction invalidate the
// baseline; absent usage or an invalid offset also requires a cold estimate
// of all messages and the actual tool catalog.
func (a *Agent) occupancy(messages []agentapi.Message, toolTokens int64, baseline usageBaseline) int64 {
	if baseline.messages >= 0 && baseline.messages <= len(messages) {
		tail := messages[baseline.messages:]
		if baseline.replayOutput > 0 && len(tail) > 0 {
			prompt := baseline.inputTokens - baseline.toolTokens
			if baseline.inputTokens <= 0 {
				prompt = a.estimator.Estimate(messages[:baseline.messages])
			}
			return max(0, prompt+toolTokens) + baseline.replayOutput + a.estimator.Estimate(tail[1:])
		}
		if baseline.inputTokens > 0 {
			return max(0, baseline.inputTokens+a.estimator.Estimate(tail)+toolTokens-baseline.toolTokens)
		}
	}
	return max(0, a.estimator.Estimate(messages)+toolTokens)
}

// endTurn emits the turn's final accumulated usage followed by its
// terminal event — the pair every non-error exit path of the loop ends
// with.
func endTurn(out chan<- agentapi.Event, total agentapi.Usage, finish agentapi.FinishReason) {
	out <- agentapi.Event{Kind: agentapi.EventUsage, Usage: &total}
	out <- agentapi.Event{Kind: agentapi.EventTurnEnd, FinishReason: finish}
}

// toError adapts a plain Go error into the *agentapi.Error that EventError
// carries. streamOnce already returns *agentapi.Error for everything that
// comes from the provider itself; errors.As (not a plain type assertion —
// this project's errorlint gate requires it) also reaches one wrapped by a
// ChatProvider implementation that does not return the contract's type
// directly.
func toError(err error) *agentapi.Error {
	var e *agentapi.Error
	if errors.As(err, &e) {
		return e
	}
	return agentapi.WrapError(agentapi.KindOf(err), err, "agent loop")
}
