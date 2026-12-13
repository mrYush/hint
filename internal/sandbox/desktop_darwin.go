//go:build darwin && !ios

package sandbox

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/mrYush/hint/internal/tool"
)

const supervisor = "/usr/local/libexec/hint-sandbox/private-job-v1/hint-seatbelt"

// Status distinguishes an installed helper from a successfully applied profile.
func Status() string {
	if _, err := exec.LookPath(supervisor); err != nil {
		return "Shell sandbox unavailable: install the Hint Seatbelt helper. Docker VM unavailable."
	}
	return "macOS Seatbelt helper installed. Policy checked at launch. " + workspaceStatus + " Docker VM unavailable."
}

func command(ctx context.Context, root tool.Root, script string) (*exec.Cmd, func() error, error) {
	if _, err := exec.LookPath(supervisor); err != nil {
		return nil, nil, unavailable("install the Hint Seatbelt helper")
	}
	m, err := newMirror(ctx, root)
	if err != nil {
		return nil, nil, err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, errors.Join(err, m.close())
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, supervisor, "--private-job", m.jobDir, script)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "TMPDIR=" + m.scratch}
	cmd.Stdin = r
	closeWriter := sync.OnceValue(w.Close)
	cmd.Cancel = closeWriter
	cmd.WaitDelay = 10 * time.Second
	finish := m.watch(cancel)
	return cmd, func() error { return errors.Join(closeWriter(), r.Close(), finish()) }, nil
}
