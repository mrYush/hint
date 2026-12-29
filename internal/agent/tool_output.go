package agent

import (
	"fmt"
	"strings"

	"github.com/mrYush/hint/internal/tool"
	"github.com/mrYush/hint/pkg/agentapi"
)

// shortenOutputs edits only text in old results. Keep the entire outstanding
// batch verbatim, including parallel results, and never modify a message
// already handed to the journal or a provider.
func (a *Agent) shortenOutputs(messages []agentapi.Message, tokens int64, shorten func(string) string) []agentapi.Message {
	end := len(messages)
	for end > 0 && messages[end-1].Role == agentapi.RoleTool {
		end--
	}
	var result []agentapi.Message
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
		if result == nil {
			result = append([]agentapi.Message(nil), messages...)
		}
		result[i].Content = parts
		// Avoid rescanning a long conversation after each individual cut.
		tokens -= a.estimator.Estimate(messages[i:i+1]) - a.estimator.Estimate(result[i:i+1])
		if !a.overflowing(tokens) {
			break
		}
	}
	if result == nil {
		return messages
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
