package openai

import (
	"fmt"

	"github.com/mrYush/hint/internal/toolname"
)

// mapToolNames rewrites only the private wire copy. A fallback client or a
// resumed session must see the original names, even on a mapping failure.
// The returned lookup belongs to this stream, never to the shared client.
func (w *wireRequest) mapToolNames() (map[string]string, error) {
	reverse := make(map[string]string, len(w.Tools))
	forward := make(map[string]string, len(w.Tools))
	mapName := func(name *string) error {
		original := *name
		if alias, ok := forward[original]; ok {
			*name = alias
			return nil
		}
		alias := toolname.ProviderAlias(original)
		if previous, ok := reverse[alias]; ok {
			return fmt.Errorf("tool names %q and %q map to the same provider name %q", previous, original, alias)
		}
		reverse[alias], forward[original] = original, alias
		*name = alias
		return nil
	}
	for i := range w.Tools {
		if err := mapName(&w.Tools[i].Function.Name); err != nil {
			return nil, err
		}
	}
	// A removed tool can still occur in the journal. Results use call IDs
	// and need no rewriting.
	for _, message := range w.Messages {
		for i := range message.ToolCalls {
			if err := mapName(&message.ToolCalls[i].Function.Name); err != nil {
				return nil, err
			}
		}
	}
	return reverse, nil
}
