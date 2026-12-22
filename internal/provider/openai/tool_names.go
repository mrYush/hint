package openai

import (
	"fmt"

	"github.com/mrYush/hint/internal/toolname"
	"github.com/mrYush/hint/pkg/agentapi"
)

// toolNames maps internal names to provider names for one request.
type toolNames struct{ forward, reverse map[string]string }

func makeToolNames(req agentapi.ChatRequest) (toolNames, error) {
	n := toolNames{forward: map[string]string{}, reverse: map[string]string{}}
	add := func(name string) error {
		if _, ok := n.forward[name]; ok {
			return nil
		}
		wire := toolname.ProviderAlias(name)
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
