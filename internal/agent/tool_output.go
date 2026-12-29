package agent

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/mrYush/hint/internal/tool"
	"github.com/mrYush/hint/pkg/agentapi"
)

// shortenOutputs edits only text in old results. Keep the entire outstanding
// batch verbatim, including parallel results, and never modify a message
// already handed to the journal or a provider.
func (a *Agent) shortenOutputs(estimate func([]agentapi.Message) int64, messages []agentapi.Message, shorten func(string) string, needMore func(int64) bool) []agentapi.Message {
	end := len(messages)
	for end > 0 && messages[end-1].Role == agentapi.RoleTool {
		end--
	}
	type reduction struct {
		index   int
		parts   []agentapi.ContentPart
		savings int64
	}
	var cuts []reduction
	for i, m := range messages[:end] {
		if m.Role != agentapi.RoleTool {
			continue
		}
		var parts []agentapi.ContentPart
		for j, p := range m.Content {
			if p.Kind != agentapi.PartText {
				continue
			}
			s := shorten(p.Text)
			if len(s) >= len(p.Text) {
				continue
			}
			if parts == nil {
				parts = append([]agentapi.ContentPart(nil), m.Content...)
			}
			parts[j].Text = s
		}
		if parts == nil {
			continue
		}
		reduced := m
		reduced.Content = parts
		// A single tool result has no replay charges from the full conversation.
		savings := a.estimator.Estimate(messages[i:i+1]) - a.estimator.Estimate([]agentapi.Message{reduced})
		cuts = append(cuts, reduction{i, parts, savings})
	}
	if len(cuts) == 0 {
		return messages
	}
	// Prefer a substantial cut over several small ones. Preserve the
	// original order for ties and never reorder the actual messages.
	slices.SortStableFunc(cuts, func(x, y reduction) int { return cmp.Compare(y.savings, x.savings) })
	result := append([]agentapi.Message(nil), messages...)
	tokens := estimate(messages)
	for _, cut := range cuts {
		result[cut.index].Content = cut.parts
		tokens -= cut.savings
		// With no configured window, finish the entire chosen stage.
		if a.limits.MaxContextTokens > 0 && !needMore(tokens) {
			break
		}
	}
	return result
}

// foldRepeatedLines keeps every distinct line, including facts in the middle
// of repetitive build logs, and reports the exact multiplicity of each run.
func foldRepeatedLines(s string) string {
	var b strings.Builder
	start := 0
	for pos := 0; pos < len(s); {
		n := strings.IndexByte(s[pos:], '\n')
		if n < 0 {
			break
		}
		line := s[pos : pos+n+1]
		pos += len(line)
		first := pos
		for strings.HasPrefix(s[pos:], line) {
			pos += len(line)
		}
		if pos-first < 64 {
			continue
		}
		b.WriteString(s[start:first])
		fmt.Fprintf(&b, "[previous line repeated %d more times]\n", (pos-first)/len(line))
		start = pos
	}
	if start == 0 {
		return s
	}
	b.WriteString(s[start:])
	return b.String()
}

// clipOutput is the last resort for older results. Use the same explicit
// omission marker and UTF-8 boundaries as the initial tool output limit.
func clipOutput(s string) string {
	return tool.Truncate(s, 1024)
}
