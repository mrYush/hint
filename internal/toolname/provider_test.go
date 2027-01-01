package toolname

import (
	"strings"
	"testing"
)

func TestEstimatedBytesBoundsProviderAlias(t *testing.T) {
	for _, name := range []string{"read_file", "a.b", "a b", "a.世界", strings.Repeat("a", 64), strings.Repeat("a", 65), strings.Repeat("b", 128)} {
		t.Run(name, func(t *testing.T) {
			alias := ProviderAlias(name)
			if got := EstimatedBytes(name); got < len(alias) || got < len(name) {
				t.Fatalf("estimate %d does not bound original %q or alias %q", got, name, alias)
			}
			if name != alias && len(alias) > MaxAliasBytes {
				t.Fatalf("alias %q exceeds max %d", alias, MaxAliasBytes)
			}
		})
	}
}

func TestProviderAliasRemainsStable(t *testing.T) {
	const want = "hint_demo_search_df8b76224b0d63a3e1b5c39e838ef333"
	if got := ProviderAlias("demo.search"); got != want {
		t.Fatalf("alias = %q, want %q", got, want)
	}
}

func TestProviderAliasLengthBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name      string
		unchanged bool
	}{
		{"A_z-09", true},
		{strings.Repeat("a", 64), true},
		{strings.Repeat("a", 65), false},
		{"a.b", false},
		{"a b", false},
		{"a.世界", false},
	} {
		name := tc.name
		alias := ProviderAlias(name)
		if !compatible.MatchString(alias) || (alias == name) != tc.unchanged {
			t.Errorf("invalid alias %q for %q", alias, name)
		}
	}
}
