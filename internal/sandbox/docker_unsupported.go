//go:build !linux || android

package sandbox

import (
	"context"
	"io"

	"github.com/mrYush/hint/internal/tool"
)

// Docker refuses to start workloads on a host without an isolated VM backend.
func Docker(context.Context, tool.Root, string, io.Writer, io.Writer) (int, error) {
	return -1, unavailable("Docker VM requires Linux x86-64")
}
