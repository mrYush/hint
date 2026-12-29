package agent

import (
	"context"
	"strings"

	"github.com/mrYush/hint/pkg/agentapi"
)

// streamResult is one [agentapi.ChatProvider.Stream] call folded into the
// shape the loop needs: the assistant [agentapi.Message] to append, why the
// stream ended, and this call's [agentapi.Usage].
type streamResult struct {
	profile         string
	message         agentapi.Message
	finish          agentapi.FinishReason
	usage           agentapi.Usage
	replayReasoning bool
	// overflow is set instead of returning an error: a context-overflow
	// ChatError is a normal, expected branch of the loop's state machine
	// (compact and retry), not a failure the caller should report as one.
	overflow         bool
	overflowProvider string
}

// streamOnce sends the estimated request snapshot to the provider and
// folds the resulting [agentapi.ChatEvent] stream into a streamResult,
// forwarding text and thinking deltas to out as they arrive so a client can
// render the answer live instead of waiting for the whole turn.
//
// Every ChatError other than context overflow becomes a Go error; the
// caller turns that into a terminal EventError. A context-overflow error
// becomes streamResult.overflow only before visible output, because the loop's reaction to it
// (compact, then retry the same request) is not a failure path.
func (a *Agent) streamOnce(ctx context.Context, req agentapi.ChatRequest, out chan<- agentapi.Event) (streamResult, error) {
	events, err := a.provider.Stream(ctx, req)
	if agentapi.KindOf(err) == agentapi.ErrContextOverflow {
		return streamResult{overflow: true}, nil
	}
	if err != nil {
		return streamResult{}, err
	}

	var text strings.Builder
	var thinking *strings.Builder
	var calls []agentapi.ToolCall
	var usage agentapi.Usage

	for ev := range events {
		switch ev.Kind {
		case agentapi.ChatTextDelta:
			text.WriteString(ev.Text)
			out <- agentapi.Event{Kind: agentapi.EventTextDelta, Text: ev.Text}
		case agentapi.ChatThinkingDelta:
			if thinking == nil {
				thinking = new(strings.Builder)
			}
			if ev.Text != "" {
				thinking.WriteString(ev.Text)
				out <- agentapi.Event{Kind: agentapi.EventThinkingDelta, Text: ev.Text}
			}
		case agentapi.ChatToolCall:
			calls = append(calls, *ev.Call)
		case agentapi.ChatUsage:
			usage = *ev.Usage
		case agentapi.ChatDone:
			result := buildStreamResult(text.String(), thinking, calls, usage, ev.FinishReason)
			result.profile = ev.Provider
			if result.profile == "" {
				result.profile = a.provider.Name()
			}
			result.replayReasoning = ev.ReplayReasoning
			if thinking != nil && ev.ReasoningOrigin != "" {
				// The router names the selected profile even when the fallback answered.
				result.message.ReplayProfile = a.provider.Name()
				result.message.ReasoningOrigin = ev.ReasoningOrigin
			}
			return result, nil
		case agentapi.ChatError:
			// Retrying after visible output would splice two answers together.
			if agentapi.KindOf(ev.Err) == agentapi.ErrContextOverflow && text.Len() == 0 && (thinking == nil || thinking.Len() == 0) {
				return streamResult{overflow: true, usage: usage, overflowProvider: ev.Err.Provider}, nil
			}
			return streamResult{}, ev.Err
		}
	}

	// [agentapi.ChatProvider] promises exactly one terminal event before the
	// channel closes; a channel that closed without one is the provider's
	// own bug, not a state this loop should silently treat as "done".
	return streamResult{}, agentapi.NewError(agentapi.ErrUnknown, "provider closed the stream without a terminal event")
}

// buildStreamResult assembles the assistant [agentapi.Message] a completed
// stream produced. Thinking is kept as its own [agentapi.PartThinking] part
// (never merged into the visible text) so a later compaction pass can drop
// it independently when the provider permits it.
func buildStreamResult(text string, thinking *strings.Builder, calls []agentapi.ToolCall, usage agentapi.Usage, finish agentapi.FinishReason) streamResult {
	var content []agentapi.ContentPart
	if thinking != nil {
		content = append(content, agentapi.Thinking(thinking.String()))
	}
	if text != "" {
		content = append(content, agentapi.Text(text))
	}
	msg := agentapi.Message{Role: agentapi.RoleAssistant, Content: content, ToolCalls: calls}
	return streamResult{message: msg, finish: finish, usage: usage}
}
