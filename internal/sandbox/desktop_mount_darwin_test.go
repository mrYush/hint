package sandbox

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mrYush/hint/internal/sandbox/workspacefs"
	"github.com/mrYush/hint/internal/tool"
	"golang.org/x/sys/unix"
)

func TestMountFailureWithInheritedStderr(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	helper := filepath.Join(dir, "failed-mount")
	script := "#!/bin/sh\n/bin/sleep 10 </dev/null >/dev/null &\nprintf '%s' \"$!\" > \"$HINT_TEST_CHILD_PID\"\nexit 1\n"
	if err := os.WriteFile(helper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		data, err := os.ReadFile(pidFile)
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		if err != nil {
			t.Error(err)
			return
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil || pid <= 0 {
			t.Errorf("invalid child PID %q: %v", data, err)
			return
		}
		if err := unix.Kill(pid, unix.SIGKILL); err != nil && !errors.Is(err, unix.ESRCH) {
			t.Error(err)
		}
	})
	job, err := prepareDesktop(helper)
	if err != nil {
		t.Fatal(err)
	}
	cleanupDesktop(t, job.cleanup)
	job.env = append(job.env, "HINT_TEST_CHILD_PID="+pidFile)
	root, err := tool.NewRoot(newMountTestProject(t))
	if err != nil {
		t.Fatal(err)
	}
	cleanupDesktop(t, root.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	viewCtx, stopView := context.WithCancel(context.WithoutCancel(ctx))
	defer stopView()
	view, err := workspacefs.New(viewCtx, root)
	if err != nil {
		t.Fatal(err)
	}
	cleanupDesktop(t, view.Close)
	stop, err := startMount(ctx, cancel, stopView, view, job)
	if stop != nil {
		cleanupDesktop(t, stop)
		t.Fatal("failed helper unexpectedly mounted a workspace")
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("mount failure must report the helper exit before the startup deadline: %v", err)
	}
}
