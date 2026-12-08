package fileundo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mrYush/hint/internal/session"
	"github.com/mrYush/hint/internal/tool"
	"github.com/mrYush/hint/internal/workspace"
)

type fixture struct {
	s    *Store
	root tool.Root
	id   string
}

func setup(t testing.TB) fixture {
	t.Helper()
	root, err := tool.NewRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	reg, err := workspace.New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reg.Close(); err != nil {
			t.Error(err)
		}
	})
	ws := reg.NewSession()
	r, info, err := ws.ToolRoot("")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	return fixture{New(session.NewStore(dir), filepath.Join(dir, "test.jsonl"), ws), r, info.ID}
}

func (f fixture) edit(t *testing.T, name, body string) {
	t.Helper()
	if err := f.s.Write(1, f.id, f.root, filepath.Join(f.root.Dir(), name), []byte(body), nil, false); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) review(t *testing.T, p *Plan) (Plan, string) {
	t.Helper()
	plan, text, err := f.s.Review(t.Context(), 1, p)
	if err != nil {
		t.Fatal(err)
	}
	return plan, text
}

func TestRecoverInterruptedRestore(t *testing.T) {
	f := setup(t)
	first := filepath.Join(f.root.Dir(), "first")
	if err := os.WriteFile(first, []byte("original"), 0640); err != nil {
		t.Fatal(err)
	}
	f.edit(t, "first", "one")
	f.edit(t, "second", "two")
	// Recreate a process exit after the first rename and before its completion record.
	j, _, err := f.s.load(1)
	if err != nil {
		t.Fatal(err)
	}
	e := &j.Entries[0]
	if err := f.s.replace(e, e.Expected, e.Data, e.Original.Mode, false, func(next stamp) error {
		e.Restoring = &next
		return f.s.save(1, j, 0)
	}); err != nil {
		t.Fatal(err)
	}
	reopened := *f.s
	f.s = &reopened
	plan, report := f.review(t, nil)
	if !strings.Contains(report, `"first": restored`) || len(plan.eligible) != 1 {
		t.Fatal(report)
	}
	// A manual change to the already restored file survives the retry.
	if err := os.WriteFile(first, []byte("manual"), 0640); err != nil {
		t.Fatal(err)
	}
	_, report = f.review(t, &plan)
	if b, err := os.ReadFile(first); err != nil || string(b) != "manual" {
		t.Fatalf("retried a finished file: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(f.root.Dir(), "second")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(report, err)
	}
}

func TestRecheckIdentityAndExpiry(t *testing.T) {
	f := setup(t)
	f.edit(t, "file", "same")
	plan, _ := f.review(t, nil)
	name := filepath.Join(f.root.Dir(), "file")
	fi, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(name, name+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("same"), fi.Mode().Perm()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(name, fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
	_, report := f.review(t, &plan)
	if !strings.Contains(report, "conflict") {
		t.Fatal(report)
	}
	old := time.Now().Add(-retention - time.Second)
	if err := os.Chtimes(f.s.path(1), old, old); err != nil {
		t.Fatal(err)
	}
	p, report := f.review(t, nil)
	if p.HasChanges() || !strings.Contains(report, "No retained") {
		t.Fatal(report)
	}
	if _, err := os.Stat(f.s.path(1)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestUndoDetachedRootAndRedirectedSymlink(t *testing.T) {
	f := setup(t)
	info, err := f.s.ws.AttachLocal(t.TempDir(), "other")
	if err != nil {
		t.Fatal(err)
	}
	root, _, err := f.s.ws.ToolRoot(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.Write(1, info.ID, root, filepath.Join(root.Dir(), "second"), []byte("secret"), nil, false); err != nil {
		t.Fatal(err)
	}
	plan, _ := f.review(t, nil)
	if err := f.s.ws.Detach(info.ID); err != nil {
		t.Fatal(err)
	}
	_, report := f.review(t, &plan)
	if !strings.Contains(report, "conflict") || strings.Contains(report, "secret") {
		t.Fatal(report)
	}
	if b, err := os.ReadFile(filepath.Join(root.Dir(), "second")); err != nil || string(b) != "secret" {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	dir := f.root.Dir()
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("user"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink("a", link); err != nil {
		t.Fatal(err)
	}
	f.edit(t, "link", "agent")
	plan, _ = f.review(t, nil)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "elsewhere"), []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("elsewhere", link); err != nil {
		t.Fatal(err)
	}
	_, report = f.review(t, &plan)
	if !strings.Contains(report, `"link": conflict`) {
		t.Fatal(report)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "elsewhere")); err != nil || string(b) != "unrelated" {
		t.Fatalf("retargeted file changed: %q %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "a")); err != nil || string(b) != "agent" {
		t.Fatal(err)
	}
}

func TestCaptureFailureAndConcurrentEdit(t *testing.T) {
	f := setup(t)
	f.edit(t, "file", "first")
	filename := filepath.Join(f.root.Dir(), "file")
	if err := os.WriteFile(filename, []byte("manual"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Write(1, f.id, f.root, filename, []byte("second"), nil, false); !errors.Is(err, errConflict) {
		t.Fatalf("manual edit: %v", err)
	}
	lock, err := f.s.sessions.LockFileEdits()
	if err != nil {
		t.Fatal(err)
	}
	err = f.s.Write(2, f.id, f.root, filename, []byte("second"), nil, false)
	if closeErr := lock.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if !errors.Is(err, session.ErrLocked) {
		t.Fatalf("concurrent capture: %v", err)
	}
	if err := f.s.Write(2, f.id, f.root, filename, make([]byte, maxFile+1), nil, false); err == nil {
		t.Fatal("accepted oversized replacement")
	}
	if b, err := os.ReadFile(filename); err != nil || string(b) != "manual" {
		t.Fatal(string(b), err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := f.s.Review(ctx, 1, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestRestoreBinaryFileWithDotDotPrefix(t *testing.T) {
	f := setup(t)
	name := filepath.Join(f.root.Dir(), "..notes")
	if err := os.WriteFile(name, []byte{0, 255}, 0600); err != nil {
		t.Fatal(err)
	}
	f.edit(t, "..notes", "text")
	plan, report := f.review(t, nil)
	if !plan.HasChanges() || !strings.Contains(report, "Binary or large file") {
		t.Fatal(report)
	}
	f.review(t, &plan)
	if data, err := os.ReadFile(name); err != nil || string(data) != "\x00\xff" {
		t.Fatalf("restored bytes: %x (%v)", data, err)
	}
}
