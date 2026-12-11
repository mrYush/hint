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

// mountTestFile uses the installed helper and checks a real workspace read through its mount.
func mountTestFile(t *testing.T, name string, contents []byte) (desktopJob, context.Context) {
	t.Helper()
	helper, err := desktopDependencies()
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, name), contents, 0600); err != nil {
		t.Fatal(err)
	}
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
	job, err := prepareDesktop(helper)
	if err != nil {
		t.Fatal(err)
	}
	cleanupDesktop(t, job.cleanup)
	unmount, err := startMount(ctx, cancel, stopView, view, job)
	if err != nil {
		t.Fatal(err)
	}
	cleanupDesktop(t, unmount)
	path := filepath.Join(job.mount+string(filepath.Separator), name)
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, contents) {
		t.Fatalf("host read through workspace mount: got %d bytes, want %d, error %v", len(got), len(contents), err)
	}
	return job, ctx
}
