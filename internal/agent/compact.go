package agent

import (
	"context"
	"strings"

	"github.com/mrYush/hint/pkg/agentapi"
)

// compactSystemPrompt instructs the default Compactor's summary call. It
// asks for prose, not tool use — the summary itself becomes one
// [agentapi.SystemMessage], so there is nothing for the model to act on.
const compactSystemPrompt = "Summarize the conversation so far for a colleague " +
	"who will continue the work. Keep task-critical facts, file paths, and " +
	"decisions. Reply with the summary text only."

// llmCompactor is the [Compactor] [New] installs by default: it asks the
// same [agentapi.ChatProvider] the agent already talks to for a plain-text
// summary, with no tools offered.
type llmCompactor struct {
	provider agentapi.ChatProvider
}

func (c *llmCompactor) Compact(ctx context.Context, messages []agentapi.Message) (string, error) {
	req := agentapi.ChatRequest{
		Messages: append([]agentapi.Message{agentapi.SystemMessage(compactSystemPrompt)}, messages...),
	}

	events, err := c.provider.Stream(ctx, req)
	if err != nil {
		return "", err
	}

	var text strings.Builder
	for ev := range events {
		switch ev.Kind {
		case agentapi.ChatTextDelta:
			text.WriteString(ev.Text)
		case agentapi.ChatError:
			return "", ev.Err
		case agentapi.ChatDone:
			if ev.FinishReason == agentapi.FinishStop {
				return text.String(), nil
			}
			if ev.FinishReason == agentapi.FinishCanceled {
				return "", context.Canceled
			}
			return "", agentapi.NewError(agentapi.ErrContextOverflow, "incomplete compaction summary")
		case agentapi.ChatThinkingDelta, agentapi.ChatToolCall, agentapi.ChatUsage:
			// A summary is plain text: reasoning, tool calls and
			// accounting from the summarizing model are ignored.
		}
	}
	return "", agentapi.NewError(agentapi.ErrUnknown, "summary stream ended without a terminal event")
}

// inputLimit reserves room for a reply independently of the soft trigger.
// A zero reserve retains the provider's final say on estimated sizes.
func (a *Agent) inputLimit() int64 {
	window := a.limits.MaxContextTokens
	return int64(window - min(window/5, max(0, a.limits.OutputReserveTokens)))
}

func (a *Agent) exceedsBudget(tokens int64) bool {
	return a.limits.MaxContextTokens > 0 && a.limits.OutputReserveTokens > 0 && tokens > a.inputLimit()
}

// Without a window only provider refusals trigger compaction. In that case
// there is no target size, so finish the current stage before retrying.
func (a *Agent) overflowing(tokens int64) bool {
	return a.limits.MaxContextTokens <= 0 || a.exceedsBudget(tokens) ||
		float64(tokens) >= a.limits.CompactThreshold*float64(a.limits.MaxContextTokens)
}

func contextLimit(reason string) *agentapi.Error {
	return agentapi.NewError(agentapi.ErrContextOverflow,
		"context overflow: %s. Start a new session or use a model with a larger context window", reason)
}

// compact publishes one checkpoint only after the chosen history shrinks.
// fixed includes tool schemas and any measured underestimate of the input.
func (a *Agent) compact(ctx context.Context, messages []agentapi.Message, fixed int64, hasTools bool, out chan<- agentapi.Event) ([]agentapi.Message, error) {
	size := func(ms []agentapi.Message) int64 { return a.estimator.Estimate(ms) + fixed }
	before := size(messages)
	replay := hasTools && a.limits.PreserveToolReasoning
	result := a.shortenOutputs(messages, before, foldRepeatedLines)
	checkpoint := &agentapi.Compaction{TokensBefore: int(before)}
	needMore := func() bool {
		after := size(result)
		return after >= before || (a.limits.MaxContextTokens > 0 && a.overflowing(after))
	}
	if !replay && needMore() {
		result = dropThinking(result)
		if needMore() {
			candidate, err := a.summarize(ctx, result, fixed)
			if err != nil {
				return nil, err
			}
			if candidate != nil {
				result = candidate.History
				checkpoint.Summary = candidate.Summary
				checkpoint.MessagesReplaced = candidate.MessagesReplaced
			}
		}
	}
	if needMore() {
		result = a.shortenOutputs(result, size(result), clipOutput)
	}
	after := size(result)
	if after >= before || a.exceedsBudget(after) {
		if replay {
			return nil, contextLimit("tool requests require reasoning from every prior turn and older tool results cannot be reduced enough")
		}
		return nil, contextLimit("cannot reduce the history safely while keeping the current exchange")
	}
	checkpoint.History = result
	checkpoint.TokensAfter = int(after)
	out <- agentapi.Event{Kind: agentapi.EventCompaction, Compaction: checkpoint}
	return result, nil
}

// summarize returns nil when a summary is unsafe, too large or unavailable
// because the provider itself ran out of context. Other failures propagate.
func (a *Agent) summarize(ctx context.Context, messages []agentapi.Message, fixed int64) (*agentapi.Compaction, error) {
	window := a.inputLimit()
	if window > 0 {
		window = max(1, window-fixed)
	}
	prefix, body, tail := splitForCompaction(messages, a.estimator.Estimate, window)
	if onlySummaries(body) {
		return nil, nil
	}
	// The summary request has its own prompt and no tool catalog.
	prompt := []agentapi.Message{agentapi.SystemMessage(compactSystemPrompt)}
	if a.exceedsBudget(a.estimator.Estimate(body) + a.estimator.Estimate(prompt)) {
		return nil, nil
	}
	text, err := a.compactor.Compact(ctx, body)
	if err != nil {
		if agentapi.KindOf(err) == agentapi.ErrContextOverflow {
			return nil, nil
		}
		return nil, agentapi.WrapError(agentapi.KindOf(err), err, "cannot summarize history for context recovery")
	}
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	result := make([]agentapi.Message, 0, len(prefix)+1+len(tail))
	result = append(result, prefix...)
	result = append(result, agentapi.SummaryMessage(text))
	result = append(result, tail...)
	if a.estimator.Estimate(result) >= a.estimator.Estimate(messages) {
		return nil, nil
	}
	return &agentapi.Compaction{MessagesReplaced: len(body), Summary: text, History: result}, nil
}

// onlySummaries prevents re-summarizing a summary without new evidence.
func onlySummaries(messages []agentapi.Message) bool {
	for _, m := range messages {
		if !m.Summary {
			return false
		}
	}
	return true
}

// dropThinking returns a copy of messages with every PartThinking content
// part removed. The caller still owns the original history.
func dropThinking(messages []agentapi.Message) []agentapi.Message {
	out := make([]agentapi.Message, len(messages))
	for i, m := range messages {
		var content []agentapi.ContentPart
		for _, p := range m.Content {
			if p.Kind == agentapi.PartThinking {
				continue
			}
			content = append(content, p)
		}
		m.Content = content
		out[i] = m
	}
	return out
}

// splitForCompaction partitions messages into three regions:
//
//   - prefix: the leading run of RoleSystem messages (the system prompt,
//     and later HINT.md) — never summarized, always kept verbatim. The
//     run ends at the first [agentapi.Message.Summary]: a summary is
//     history, not prompt, so a later compaction folds it into the new
//     summary instead of letting summaries pile up untouched.
//   - tail: from the last RoleUser message onward — the current,
//     unanswered exchange. Cutting into it would show the model a summary
//     of a conversation turn it has not finished yet.
//   - body: everything between prefix and tail — the only region a
//     [Compactor] ever sees.
//
// If tail alone is heavier than half the window, it is shrunk to the
// anchoring user message plus only its last assistant/tool exchange,
// pushing the earlier rounds of the same unanswered turn into body. The
// shrink always keeps whole groups — a RoleAssistant message together with
// every RoleTool message answering its ToolCalls — so a tool call is never
// separated from its own result.
func splitForCompaction(messages []agentapi.Message, estimate func([]agentapi.Message) int64, window int64) (prefix, body, tail []agentapi.Message) {
	i := 0
	for i < len(messages) && messages[i].Role == agentapi.RoleSystem && !messages[i].Summary {
		i++
	}
	prefix = messages[:i]
	rest := messages[i:]

	tailStart := -1
	for j := len(rest) - 1; j >= 0; j-- {
		if rest[j].Role == agentapi.RoleUser {
			tailStart = j
			break
		}
	}
	if tailStart < 0 {
		// No RoleUser in rest at all: there is no "current exchange" to
		// protect, so everything after prefix is fair game for the
		// summarizer.
		return prefix, rest, nil
	}
	tail = rest[tailStart:]
	body = append([]agentapi.Message{}, rest[:tailStart]...)

	if window > 0 && estimate(tail) > window/2 {
		groups := tailGroups(tail)
		if len(groups) > 2 {
			middle := groups[1 : len(groups)-1]
			for _, g := range middle {
				body = append(body, g...)
			}
			tail = append(append([]agentapi.Message{}, groups[0]...), groups[len(groups)-1]...)
		}
	}
	return prefix, body, tail
}

// tailGroups splits tail — which starts with the anchoring RoleUser message
// — into units that must never be pulled apart: the user message is its own
// group, and every following RoleAssistant message is grouped with the
// RoleTool messages that answer its ToolCalls.
func tailGroups(tail []agentapi.Message) [][]agentapi.Message {
	var groups [][]agentapi.Message
	i := 0
	for i < len(tail) {
		start := i
		i++
		for i < len(tail) && tail[i].Role == agentapi.RoleTool {
			i++
		}
		groups = append(groups, tail[start:i])
	}
	return groups
}
