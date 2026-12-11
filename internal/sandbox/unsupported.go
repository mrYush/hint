//go:build !linux

package sandbox

import (
	"context"
	"io"
	"os/exec"
	"runtime"

	"github.com/mrYush/hint/internal/tool"
)

func command(context.Context, tool.Root, string) (*exec.Cmd, func() error, error) {
	return nil, nil, unavailable("no verified native backend on " + runtime.GOOS)
}

// Status reports that this core cannot launch sandboxed jobs on the current system.
func Status() string { return "Native shell and Docker sandboxes unavailable on " + runtime.GOOS + "." }

// Docker refuses to start workloads on a host without an isolated VM backend.
func Docker(context.Context, tool.Root, string, io.Writer, io.Writer) (int, error) {
	return -1, unavailable("Docker VM requires Linux x86-64")
}
