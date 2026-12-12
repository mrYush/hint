//go:build (darwin && !ios) || windows || (linux && !android)

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mrYush/hint/internal/tool"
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

func put(t *testing.T, dir, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func checkFile(t *testing.T, dir, name, data string) {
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
	if err = finish(); err != nil {
		t.Fatal(err)
	}
	missing(t, r.Dir(), "unpublished")
	missing(t, filepath.Dir(m.dir), filepath.Base(m.dir))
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
			var prepare, refresh, cleanup time.Duration
			for b.Loop() {
				start := time.Now()
				m, err := newMirror(b.Context(), r)
				if err != nil {
					b.Fatal(err)
				}
				prepare += time.Since(start)
				start = time.Now()
				err = m.sync()
				refresh += time.Since(start)
				start = time.Now()
				if err = errors.Join(err, m.close()); err != nil {
					b.Fatal(err)
				}
				cleanup += time.Since(start)
			}
			for name, duration := range map[string]time.Duration{"prepare": prepare, "unchanged": refresh, "cleanup": cleanup} {
				b.ReportMetric(float64(duration.Microseconds())/float64(b.N)/1000, name+"-ms/op")
			}
		})
	}
}
