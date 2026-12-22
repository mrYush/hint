// Package toolname provides names compatible with strict function providers.
package toolname

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
)

const (
	prefixLimit = 23
	digestBytes = 16
	// MaxAliasBytes is the largest alias generated for an incompatible name.
	MaxAliasBytes = len("hint__") + prefixLimit + digestBytes*2
)

var compatible = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ProviderAlias returns the deterministic name used by strict providers.
func ProviderAlias(name string) string {
	if compatible.MatchString(name) {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	var prefix strings.Builder
	for i := 0; i < len(name) && prefix.Len() < prefixLimit; i++ {
		ch := name[i]
		if ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '_' || ch == '-' {
			prefix.WriteByte(ch)
		} else {
			prefix.WriteByte('_')
		}
	}
	return fmt.Sprintf("hint_%s_%x", prefix.String(), sum[:digestBytes])
}

// EstimatedBytes bounds either the original name or its provider alias.
// This also covers a fallback to a provider that uses the original name.
func EstimatedBytes(name string) int {
	if compatible.MatchString(name) {
		return len(name)
	}
	aliasBytes := len("hint__") + min(len(name), prefixLimit) + digestBytes*2
	return max(len(name), aliasBytes)
}
