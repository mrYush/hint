//go:build darwin || windows

package sandbox

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/mrYush/hint/internal/sandbox/workspacefs"
	"github.com/mrYush/hint/internal/tool"
)

func requireDesktopMount(t *testing.T) {
	t.Helper()
	switch os.Getenv("HINT_TEST_NATIVE_SHELL") {
	case "required":
	case "", "unavailable":
		t.Skip("set HINT_TEST_NATIVE_SHELL=required to exercise the installed desktop helper")
	default:
		t.Fatal("invalid HINT_TEST_NATIVE_SHELL")
	}
}

func cleanupDesktop(t *testing.T, closeResource func() error) {
	t.Helper()
	t.Cleanup(func() {
		if err := closeResource(); err != nil {
			t.Error(err)
		}
	})
}

func newDesktopTestJob(t *testing.T) desktopJob {
	t.Helper()
	helper, err := desktopDependencies()
	if err != nil {
		t.Fatal(err)
	}
	job, err := prepareDesktop(helper)
	if err != nil {
		t.Fatal(err)
	}
	cleanupDesktop(t, job.cleanup)
	return job
}

const mountMarkerFile = "mount-check.txt"
const mountMarkerText = "workspace mount ready"

func newMountTestProject(t *testing.T) string {
	t.Helper()
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, mountMarkerFile), []byte(mountMarkerText), 0600); err != nil {
		t.Fatal(err)
	}
	return project
}

// mountTestWorkspace verifies the mounted file against its original before testing sandbox access.
func mountTestWorkspace(t *testing.T, job desktopJob, project, name string) context.Context {
	t.Helper()
	root, err := tool.NewRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	cleanupDesktop(t, root.Close)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	viewCtx, stopView := context.WithCancel(context.WithoutCancel(ctx))
	t.Cleanup(stopView)
	view, err := workspacefs.New(viewCtx, root)
	if err != nil {
		t.Fatal(err)
	}
	cleanupDesktop(t, view.Close)
	unmount, err := startMount(ctx, cancel, stopView, view, job)
	if err != nil {
		t.Fatal(err)
	}
	cleanupDesktop(t, unmount)
	want, err := os.ReadFile(filepath.Join(project, name))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(job.mount+string(filepath.Separator), name)
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("host read of %s through workspace mount: got %d bytes, want %d, error %v", name, len(got), len(want), err)
	}
	return ctx
}
