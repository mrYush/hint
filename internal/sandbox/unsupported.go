//go:build android || ios || (!linux && !windows && !darwin)

package sandbox

import (
	"context"
	"os/exec"
	"runtime"

	"github.com/mrYush/hint/internal/tool"
)

func command(context.Context, tool.Root, string) (*exec.Cmd, func() error, error) {
	return nil, nil, unavailable("no verified native backend on " + runtime.GOOS)
}

// Status reports that this core cannot launch sandboxed jobs on the current system.
func Status() string { return "Native shell and Docker sandboxes unavailable on " + runtime.GOOS + "." }
