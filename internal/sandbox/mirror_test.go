//go:build (darwin && !ios) || windows || (linux && !android)

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mrYush/hint/internal/tool"
	"github.com/mrYush/hint/internal/workspace"
)

func testRoot(t *testing.T) tool.Root {
	t.Helper()
	r, err := tool.NewRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	})
	return r
}

func put(t testing.TB, dir, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func checkFile(t testing.TB, dir, name, data string) {
	t.Helper()
	p := filepath.Join(dir, name)
	got, err := os.ReadFile(p)
	if err != nil || string(got) != data {
		t.Fatalf("%s = %q, %v, want %q", p, got, err, data)
	}
}

func missing(t *testing.T, dir, name string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected no %s, got %v", name, err)
	}
}

func TestMirrorPolicy(t *testing.T) {
	r := testRoot(t)
	r = r.Deny(filepath.Join(r.Dir(), "secret"), filepath.Join(r.Dir(), "later"))
	for _, p := range []string{"secret", ".env", "normal", "linked"} {
		put(t, r.Dir(), p, "original")
	}
	if err := os.Link(filepath.Join(r.Dir(), "linked"), filepath.Join(r.Dir(), "alias")); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink("normal", filepath.Join(r.Dir(), "link")); err != nil {
			t.Fatal(err)
		}
	}
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	}()
	for _, p := range []string{"secret", ".env", "link", "alias", "linked", "later"} {
		missing(t, m.dir, p)
	}
	checkFile(t, m.dir, "normal", "original")
	put(t, m.dir, "normal", "edited")
	checkFile(t, r.Dir(), "normal", "original")
	put(t, r.Dir(), "later", "private")
	put(t, m.dir, "secret", "shadow")
	if err = m.sync(); err == nil {
		t.Fatal("write to protected path was not reported")
	}
	if err = os.Remove(filepath.Join(m.dir, "secret")); err != nil {
		t.Fatal(err)
	}
	put(t, m.dir, ".env", "shadow")
	if err := os.Mkdir(filepath.Join(m.dir, "output"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, m.dir, "output/result", "success")
	if err := m.sync(); err != nil {
		t.Fatal(err)
	}
	missing(t, m.dir, "later")
	checkFile(t, r.Dir(), "secret", "original")
	checkFile(t, r.Dir(), ".env", "original")
	checkFile(t, r.Dir(), "normal", "edited")
	checkFile(t, r.Dir(), "output/result", "success")
	put(t, r.Dir(), "normal", "editor")
	put(t, m.dir, "normal", "shell")
	if err := m.sync(); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatal(err)
	}
	checkFile(t, r.Dir(), "normal", "editor")
}

func startTestMirror(t *testing.T, r tool.Root) *mirror {
	t.Helper()
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	})
	return m
}

func touchFile(t testing.TB, dir, name string, stamp time.Time) {
	t.Helper()
	if err := os.Chtimes(filepath.Join(dir, name), stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

// Platform fixtures set dates outside the range of UnixNano using their native API.
func checkMirrorStoredTime(t *testing.T, r tool.Root, want fileTime) {
	t.Helper()
	info, err := os.Stat(filepath.Join(r.Dir(), "source"))
	if err != nil {
		t.Fatal(err)
	}
	if modificationTime(info) != want {
		t.Skip("test filesystem cannot store this timestamp")
	}
	m := startTestMirror(t, r)
	info, err = os.Stat(filepath.Join(m.dir, "source"))
	if err != nil {
		t.Fatal(err)
	}
	if got := modificationTime(info); got != want {
		t.Fatalf("copied timestamp = %v, want %v", got, want)
	}
}

func TestMirrorModificationTimes(t *testing.T) {
	r := testRoot(t)
	stamp := time.Unix(1600000000, 123456000)
	checkTime := func(from, to string) {
		t.Helper()
		src, err := os.Stat(filepath.Join(from, "source"))
		if err != nil {
			t.Fatal(err)
		}
		// Let the destination filesystem round the time of a separate reference file.
		put(t, to, ".mtime-reference", "")
		touchFile(t, to, ".mtime-reference", src.ModTime())
		ref, err := os.Stat(filepath.Join(to, ".mtime-reference"))
		if err != nil {
			t.Fatal(err)
		}
		dst, err := os.Stat(filepath.Join(to, "source"))
		if err != nil || !dst.ModTime().Equal(ref.ModTime()) {
			t.Fatalf("copied timestamp: got %v (%v), want %v", dst, err, ref.ModTime())
		}
	}
	put(t, r.Dir(), "source", "initial")
	touchFile(t, r.Dir(), "source", stamp)
	m := startTestMirror(t, r)
	checkTime(r.Dir(), m.dir)
	// A touch changes build dependencies even when the digest stays the same.
	stamp = stamp.Add(time.Hour)
	touchFile(t, r.Dir(), "source", stamp)
	if err := m.sync(); err != nil {
		t.Fatal(err)
	}
	checkTime(r.Dir(), m.dir)
	stamp = stamp.Add(time.Hour)
	put(t, m.dir, "source", "updated")
	touchFile(t, m.dir, "source", stamp)
	if err := m.sync(); err != nil {
		t.Fatal(err)
	}
	checkTime(m.dir, r.Dir())
	checkFile(t, r.Dir(), "source", "updated")
}

func TestMirrorIncrementalMake(t *testing.T) {
	makePath, err := exec.LookPath("make")
	if err != nil {
		t.Skip("requires make")
	}
	r := testRoot(t)
	put(t, r.Dir(), "Makefile", "main.o: main.c\n\tcp main.c main.o\n")
	put(t, r.Dir(), "main.c", "new")
	put(t, r.Dir(), "main.o", "old")
	stamp := time.Now().Add(-time.Hour)
	touchFile(t, r.Dir(), "main.o", stamp)
	m := startTestMirror(t, r)
	checkMake := func(want int) {
		t.Helper()
		for _, dir := range []string{r.Dir(), m.dir} {
			cmd := exec.CommandContext(t.Context(), makePath, "-q", "main.o")
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want {
				t.Fatalf("make -q in %s: want exit %d, got %v: %s", dir, want, err, out)
			}
		}
	}
	checkMake(1)
	touchFile(t, r.Dir(), "main.c", stamp.Add(-time.Hour))
	if err := m.sync(); err != nil {
		t.Fatal(err)
	}
	checkMake(0)

	// Conflicting touches put the source on opposite sides of its target time.
	touchFile(t, r.Dir(), "main.c", stamp.Add(time.Minute))
	touchFile(t, m.dir, "main.c", stamp.Add(-time.Minute))
	for range 2 {
		if err := m.sync(); err != nil {
			t.Fatal(err)
		}
		checkMake(1)
	}
}

func TestMirrorTouchPreservesOpenWriter(t *testing.T) {
	for _, side := range []string{"host", "job"} {
		t.Run(side, func(t *testing.T) {
			r := testRoot(t)
			put(t, r.Dir(), "out", "first")
			m := startTestMirror(t, r)
			from, to := r.Dir(), m.dir
			if side == "job" {
				from, to = to, from
			}
			f, err := os.OpenFile(filepath.Join(to, "out"), os.O_WRONLY|os.O_APPEND, 0)
			if err != nil {
				t.Fatal(err)
			}
			touchFile(t, from, "out", time.Unix(1600000000, 0))
			err = m.sync()
			if err == nil {
				_, err = f.WriteString("-second")
			}
			if err := errors.Join(err, f.Close()); err != nil {
				t.Fatal(err)
			}
			if err := m.sync(); err != nil {
				t.Fatal(err)
			}
			checkFile(t, from, "out", "first-second")
			checkFile(t, to, "out", "first-second")
		})
	}
}

func TestMirrorTouchPreservesLateContentEdit(t *testing.T) {
	r := testRoot(t)
	put(t, r.Dir(), "out", "initial")
	m := startTestMirror(t, r)
	old := m.base["out"].host
	touchFile(t, m.dir, "out", time.Unix(1600000000, 0))
	want, _, err := m.job.inspect("out", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	put(t, r.Dir(), "out", "editor save")
	if _, err := transfer(m.job, m.host, "out", want, old); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("expected a conflict, got %v", err)
	}
	checkFile(t, r.Dir(), "out", "editor save")
}

func TestMirrorTouchRevokedAtCommit(t *testing.T) {
	const original = "original"
	old := time.Unix(1600000000, 0)
	want := old.Add(time.Hour)
	for _, tc := range []struct {
		name, edit string
		expected   time.Time
	}{
		{"restore timestamp", "", old},
		{"preserve subsequent edit", "later editor save", want.Add(time.Hour)},
		{"preserve same-size edit with same timestamp", "modified", want},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := testRoot(t)
			const name = "out"
			put(t, r.Dir(), name, original)
			touchFile(t, r.Dir(), name, old)
			m := startTestMirror(t, r)
			touchFile(t, m.dir, name, want)
			denied := false
			path := filepath.Join(r.Dir(), name)
			m.host.root = r.WithAccessCheck(func(abs string) error {
				if abs != path {
					return nil
				}
				info, err := os.Stat(path)
				if err != nil || !info.ModTime().Equal(want) {
					return err
				}
				denied = true
				if tc.edit != "" {
					put(t, r.Dir(), name, tc.edit)
					touchFile(t, r.Dir(), name, tc.expected)
				}
				return fs.ErrPermission
			})
			err := m.sync()
			if !denied || !errors.Is(err, fs.ErrPermission) {
				t.Fatalf("expected revoked grant, denied=%v, got %v", denied, err)
			}
			if tc.edit != "" {
				checkFile(t, r.Dir(), name, tc.edit)
				if !strings.Contains(err.Error(), "conflict") {
					t.Fatalf("expected an edit conflict, got %v", err)
				}
			}
			info, err := os.Stat(path)
			if err != nil || !info.ModTime().Equal(tc.expected) {
				t.Fatalf("after revocation: got %v (%v), want mtime %v", info, err, tc.expected)
			}
		})
	}
}

func TestMirrorLiveExchange(t *testing.T) {
	r := testRoot(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m, err := newMirror(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	finish := m.watch(cancel)
	defer func() {
		if err := finish(); err != nil {
			t.Error(err)
		}
		missing(t, filepath.Dir(m.dir), filepath.Base(m.dir))
	}()
	exchange := func(from, to, name string) {
		missing(t, to, name)
		put(t, from, name, "delivered")
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
			if b, err := os.ReadFile(filepath.Join(to, name)); err == nil && string(b) == "delivered" {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("no exchange", name)
	}
	exchange(m.dir, r.Dir(), "generated")
	exchange(r.Dir(), m.dir, "editor-reply")
}

func TestMirrorSkipsNestedWorkspaceRoots(t *testing.T) {
	r := testRoot(t)
	registry, err := workspace.New(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := registry.Close(); err != nil {
			t.Error(err)
		}
	})
	session := registry.NewSession()
	for _, name := range []string{"repo/.git", "submodule", "attached"} {
		if err := os.MkdirAll(filepath.Join(r.Dir(), name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	put(t, r.Dir(), "submodule/.git", "gitdir: ../modules/submodule")
	if _, err := session.AttachLocal(filepath.Join(r.Dir(), "attached"), "attached"); err != nil {
		t.Fatal(err)
	}
	root, _, err := session.ToolRoot("primary")
	if err != nil {
		t.Fatal(err)
	}
	put(t, r.Dir(), "sibling", "initial")
	m, err := newMirror(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	}()
	for _, name := range []string{"repo", "submodule", "attached"} {
		missing(t, m.dir, name)
	}
	checkFile(t, m.dir, "sibling", "initial")
	put(t, m.dir, "sibling", "edited")
	if err := m.sync(); err != nil {
		t.Fatal(err)
	}
	checkFile(t, r.Dir(), "sibling", "edited")
	if err := os.Mkdir(filepath.Join(m.dir, "repo"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, m.dir, "repo/output", "pending")
	if err := m.sync(); !errors.Is(err, workspace.ErrBoundary) {
		t.Fatalf("expected a refusal to publish into a nested root, got %v", err)
	}
	missing(t, r.Dir(), "repo/output")
}

func TestMirrorRevocation(t *testing.T) {
	r := testRoot(t)
	revoked := false
	r = r.WithAccessCheck(func(string) error {
		if revoked {
			return fs.ErrPermission
		}
		return nil
	})
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	put(t, m.dir, "private-write", "no")
	revoked = true
	if err = m.sync(); err == nil {
		t.Fatal("grant no longer valid")
	}
	missing(t, r.Dir(), "private-write")
	if err = m.close(); err != nil {
		t.Fatal(err)
	}
}

func TestMirrorRefusesAliasPublication(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires local symlink rights")
	}
	r := testRoot(t)
	outside := t.TempDir()
	put(t, outside, "data", "unchanged")
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	}()
	if err := os.Symlink(filepath.Join(outside, "data"), filepath.Join(r.Dir(), "result")); err != nil {
		t.Fatal(err)
	}
	put(t, m.dir, "result", "bad")
	if err = m.sync(); err == nil {
		t.Fatal("published over link")
	}
	checkFile(t, outside, "data", "unchanged")
}

func TestMirrorRootPolicy(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{home, filepath.Dir(home), filepath.Join(home, ".ssh"), os.TempDir()} {
		if projectAllowed(p, home) {
			t.Errorf("accepted broad root %s", p)
		}
	}
}

func TestMirrorCancelDiscardsUnpublishedFiles(t *testing.T) {
	r := testRoot(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m, err := newMirror(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	put(t, m.dir, "unpublished", "pending")
	cancel()
	finish := m.watch(cancel)
	if err = finish(); !errors.Is(err, ErrIncompleteSync) || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	missing(t, r.Dir(), "unpublished")
	missing(t, filepath.Dir(m.jobDir), filepath.Base(m.jobDir))
}

func TestMirrorFinalPassDeadline(t *testing.T) {
	r := testRoot(t)
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	put(t, m.dir, "result", "pending")
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	m.job.ctx, m.host.ctx = ctx, ctx
	m.host.root = r.WithAccessCheck(func(path string) error {
		if filepath.Base(path) == "result" {
			// The process has exited. The deadline expires during publication.
			<-ctx.Done()
		}
		return ctx.Err()
	})
	finish := m.watch(cancel)
	if err = finish(); !errors.Is(err, ErrIncompleteSync) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("finalization reported the wrong result: %v", err)
	}
	missing(t, r.Dir(), "result")
	missing(t, filepath.Dir(m.jobDir), filepath.Base(m.jobDir))
}

func TestMirrorPreservesEditorSaveAfterScan(t *testing.T) {
	r := testRoot(t)
	put(t, r.Dir(), "source", "initial")
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	}()
	put(t, m.dir, "source", "job")
	current, _, err := m.job.inspect("source", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	// Force an atomic save after staging but before publishing the replacement.
	saved := false
	m.host.root = r.WithAccessCheck(func(path string) error {
		if filepath.Base(path) == "source" && !saved {
			stages, err := filepath.Glob(filepath.Join(r.Dir(), ".hint-transfer-*"))
			if err != nil {
				return err
			}
			if len(stages) > 0 {
				saved = true
				put(t, r.Dir(), "editor-temp", "editor")
				return os.Rename(filepath.Join(r.Dir(), "editor-temp"), path)
			}
		}
		return nil
	})
	_, err = transfer(m.job, m.host, "source", current, m.base["source"].host)
	if !saved || err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("expected a late editor conflict, saved=%v, err=%v", saved, err)
	}
	checkFile(t, r.Dir(), "source", "editor")
	if files, err := os.ReadDir(r.Dir()); err != nil || len(files) != 1 {
		t.Fatalf("unexpected recovery files %v, %v", files, err)
	}
}

func TestMirrorNeverOverwritesNewerSaveDuringRecovery(t *testing.T) {
	r := testRoot(t)
	put(t, r.Dir(), "source", "initial")
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	}()
	put(t, m.dir, "source", "job")
	current, _, err := m.job.inspect("source", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	put(t, r.Dir(), "source", "first save")
	var saved string
	m.host.root = r.WithAccessCheck(func(path string) error {
		if strings.HasPrefix(filepath.Base(path), ".hint-recovery-") && saved == "" {
			saved = filepath.Base(path)
			put(t, r.Dir(), "editor-temp", "newest")
			return os.Rename(filepath.Join(r.Dir(), "editor-temp"), filepath.Join(r.Dir(), "source"))
		}
		return nil
	})
	_, err = transfer(m.job, m.host, "source", current, m.base["source"].host)
	if err == nil || saved == "" || !strings.Contains(err.Error(), saved) {
		t.Fatalf("missing recovery location: %v", err)
	}
	checkFile(t, r.Dir(), "source", "newest")
	checkFile(t, r.Dir(), saved, "first save")
}

func TestMirrorMixedErrorsStopTheJob(t *testing.T) {
	busy := unstable("log")
	if !onlyUnstable(errors.Join(busy, nil)) || onlyUnstable(errors.Join(busy, fs.ErrPermission)) {
		t.Fatal("only a transient read without any cleanup errors can be retried")
	}
}

func TestMirrorRestoresOnRevocationDuringPublication(t *testing.T) {
	r := testRoot(t)
	put(t, r.Dir(), "source", "initial")
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	}()
	put(t, m.dir, "source", "job")
	displaced := false
	m.host.root = r.WithAccessCheck(func(path string) error {
		if strings.HasPrefix(filepath.Base(path), ".hint-recovery-") {
			displaced = true
		}
		if displaced && filepath.Base(path) == "source" {
			return fs.ErrPermission
		}
		return nil
	})
	if err = m.sync(); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("expected a revoked grant, got %v", err)
	}
	checkFile(t, r.Dir(), "source", "initial")
	if files, err := os.ReadDir(r.Dir()); err != nil || len(files) != 1 {
		t.Fatalf("unexpected recovery files %v, %v", files, err)
	}
}

func TestMirrorRetriesFileModifiedDuringHash(t *testing.T) {
	r := testRoot(t)
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	}()
	put(t, m.dir, "busy", "partial")
	reads := 0
	m.job.root = m.job.root.WithAccessCheck(func(path string) error {
		if filepath.Base(path) == "busy" {
			// Change size during the post-read handle verification.
			reads++
			if reads == 3 {
				put(t, m.dir, "busy", "complete contents")
			}
		}
		return nil
	})
	if err = m.syncPass(); !errors.Is(err, errUnstable) {
		t.Fatalf("expected an unstable read, got %v", err)
	}
	missing(t, r.Dir(), "busy")
	if err = m.sync(); err != nil {
		t.Fatal(err)
	}
	checkFile(t, r.Dir(), "busy", "complete contents")
}

func TestMirrorRetriesBusyFileAndPublishesOtherFiles(t *testing.T) {
	r := testRoot(t)
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	}()
	put(t, m.scratch, "temp", "private")
	put(t, m.dir, "busy", "partial")
	put(t, m.dir, "stable", "ready")
	// Change the source between the scan and the staged copy.
	changed := false
	m.host.root = r.WithAccessCheck(func(path string) error {
		if !changed && filepath.Base(path) == "busy" {
			changed = true
			put(t, m.dir, "busy", "complete")
		}
		return nil
	})
	if err = m.syncPass(); !errors.Is(err, errUnstable) {
		t.Fatalf("expected a transient write: %v", err)
	}
	checkFile(t, r.Dir(), "stable", "ready")
	missing(t, r.Dir(), "busy")
	if err = m.sync(); err != nil {
		t.Fatal(err)
	}
	checkFile(t, r.Dir(), "busy", "complete")
	missing(t, r.Dir(), "temp")
}

func TestMirrorDeletionStaysPrivate(t *testing.T) {
	r := testRoot(t)
	put(t, r.Dir(), "input", "keep")
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	}()
	if err = os.Remove(filepath.Join(m.dir, "input")); err != nil {
		t.Fatal(err)
	}
	if err = m.sync(); err != nil {
		t.Fatal(err)
	}
	missing(t, m.dir, "input")
	checkFile(t, r.Dir(), "input", "keep")

	// A temporary hard link hides the host file for one scan. When it
	// becomes visible again the job's private deletion must still hold.
	if err := os.Link(filepath.Join(r.Dir(), "input"), filepath.Join(r.Dir(), ".alias")); err != nil {
		t.Fatal(err)
	}
	if err := m.sync(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.Dir(), ".alias")); err != nil {
		t.Fatal(err)
	}
	if err := m.sync(); err != nil {
		t.Fatal(err)
	}
	missing(t, m.dir, "input")
	checkFile(t, r.Dir(), "input", "keep")
}

func TestMirrorRecreateAfterBothSidesDelete(t *testing.T) {
	for _, tc := range []struct {
		name, host, job string
	}{
		{"host original", "original", ""},
		{"host changed", "changed", ""},
		{"job original", "", "original"},
		{"job changed", "", "changed"},
		{"both agree", "changed", "changed"},
		{"conflicting additions", "original", "changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := testRoot(t)
			put(t, r.Dir(), "input", "original")
			m, err := newMirror(t.Context(), r)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := m.close(); err != nil {
					t.Error(err)
				}
			}()
			for _, dir := range []string{r.Dir(), m.dir} {
				if err := os.Remove(filepath.Join(dir, "input")); err != nil {
					t.Fatal(err)
				}
			}
			if err := m.sync(); err != nil {
				t.Fatal(err)
			}
			missing(t, r.Dir(), "input")
			missing(t, m.dir, "input")

			if tc.host != "" {
				put(t, r.Dir(), "input", tc.host)
			}
			if tc.job != "" {
				put(t, m.dir, "input", tc.job)
			}
			err = m.sync()
			if tc.host != "" && tc.job != "" && tc.host != tc.job {
				if err == nil || !strings.Contains(err.Error(), "conflict") {
					t.Fatalf("expected conflicting additions, got %v", err)
				}
				checkFile(t, r.Dir(), "input", tc.host)
				checkFile(t, m.dir, "input", tc.job)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := tc.host
			if want == "" {
				want = tc.job
			}
			checkFile(t, r.Dir(), "input", want)
			checkFile(t, m.dir, "input", want)
		})
	}
}

func TestMirrorWatchRejectsUnauthorisedPublication(t *testing.T) {
	r := testRoot(t)
	r = r.Deny(filepath.Join(r.Dir(), "core-data"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m, err := newMirror(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	finish := m.watch(cancel)
	put(t, m.dir, "core-data", "deny")
	select {
	case <-ctx.Done():
	case <-time.After(4 * time.Second):
		t.Error("grant violation did not stop the job")
	}
	if err = finish(); err == nil || !strings.Contains(err.Error(), "protected") {
		t.Fatalf("expected a publication error: %v", err)
	}
	missing(t, r.Dir(), "core-data")
}

// BenchmarkMirror separates file exchange from shell startup and compiler time.
// Use -benchtime=1x -count=3 on small boards to keep the workload bounded.
func BenchmarkMirror(b *testing.B) {
	for _, count := range []int{100, 1000, 5000} {
		b.Run(fmt.Sprintf("%d-files", count), func(b *testing.B) {
			r, err := tool.NewRoot(b.TempDir())
			if err != nil {
				b.Fatal(err)
			}
			defer func() {
				if err := r.Close(); err != nil {
					b.Fatal(err)
				}
			}()
			data := make([]byte, 4096)
			for i := range count {
				if err := os.WriteFile(filepath.Join(r.Dir(), fmt.Sprintf("file-%05d", i)), data, 0600); err != nil {
					b.Fatal(err)
				}
			}
			editorData := strings.Repeat("e", len(data))
			jobData := strings.Repeat("j", len(data))
			var prepare, refresh, editorEdit, jobEdit, cleanup time.Duration
			run := func() {
				start := time.Now()
				m, err := newMirror(b.Context(), r)
				if err != nil {
					b.Fatal(err)
				}
				prepare += time.Since(start)
				defer func() {
					start := time.Now()
					if err := m.close(); err != nil {
						b.Error(err)
					}
					cleanup += time.Since(start)
				}()
				start = time.Now()
				if err = m.sync(); err != nil {
					b.Fatal(err)
				}
				refresh += time.Since(start)
				editorEdit += benchmarkMirrorEdit(b, m, r.Dir(), m.dir, editorData)
				jobEdit += benchmarkMirrorEdit(b, m, m.dir, r.Dir(), jobData)
			}
			for b.Loop() {
				run()
			}
			for name, duration := range map[string]time.Duration{
				"prepare": prepare, "unchanged": refresh, "editor-to-job": editorEdit,
				"job-to-editor": jobEdit, "cleanup": cleanup,
			} {
				b.ReportMetric(float64(duration.Microseconds())/float64(b.N)/1000, name+"-ms/op")
			}
		})
	}
}

// Measure a complete scan and publication, excluding the fixture write and verification.
func benchmarkMirrorEdit(b *testing.B, m *mirror, source, destination, content string) time.Duration {
	b.Helper()
	const name = "file-00000"
	put(b, source, name, content)
	start := time.Now()
	err := m.sync()
	elapsed := time.Since(start)
	if err != nil {
		b.Fatal(err)
	}
	checkFile(b, destination, name, content)
	return elapsed
}
