package openai

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"

	"github.com/mrYush/hint/pkg/agentapi"
)

var providerToolName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// toolNames maps internal names to provider names for one request.
type toolNames struct{ forward, reverse map[string]string }

func makeToolNames(req agentapi.ChatRequest) (toolNames, error) {
	n := toolNames{forward: map[string]string{}, reverse: map[string]string{}}
	add := func(name string) error {
		if _, ok := n.forward[name]; ok {
			return nil
		}
		wire := name
		if !providerToolName.MatchString(name) {
			sum := sha256.Sum256([]byte(name))
			// Keep a readable prefix for the model while the digest distinguishes
			// names that normalize to the same prefix or exceed the limit.
			var prefix strings.Builder
			for i := 0; i < len(name) && prefix.Len() < 23; i++ {
				ch := name[i]
				if ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '_' || ch == '-' {
					prefix.WriteByte(ch)
				} else {
					prefix.WriteByte('_')
				}
			}
			wire = fmt.Sprintf("hint_%s_%x", prefix.String(), sum[:16])
		}
		if previous, ok := n.reverse[wire]; ok && previous != name {
			return fmt.Errorf("tool names %q and %q map to the same provider name %q", previous, name, wire)
		}
		n.forward[name], n.reverse[wire] = wire, name
		return nil
	}
	for _, t := range req.Tools {
		if err := add(t.Name); err != nil {
			return n, err
		}
	}
	for _, m := range req.Messages {
		for _, c := range m.ToolCalls {
			if err := add(c.Name); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}
