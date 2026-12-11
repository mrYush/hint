//go:build !linux

package sandbox

import (
	"context"
	"github.com/mrYush/hint/internal/tool"
	"io"
)

// Docker refuses to start workloads on a host without an isolated VM backend.
func Docker(context.Context, tool.Root, string, io.Writer, io.Writer) (int, error) {
	return -1, unavailable("Docker VM requires Linux x86-64")
}
