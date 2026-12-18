//go:build (darwin && !ios) || windows || (linux && !android)

package sandbox

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMirrorPlatformFileNames(t *testing.T) {
	r := testRoot(t)
	names := []string{"result-12:30.txt", "literal\\name", "trailing.", "trailing "}
	if runtime.GOOS != "windows" {
		for _, name := range names {
			put(t, r.Dir(), name, "input")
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
	for _, name := range names {
		if runtime.GOOS == "windows" {
			if _, err := m.job.resolve("/" + name); !errors.Is(err, fs.ErrPermission) {
				t.Errorf("accepted Windows alias %q: %v", name, err)
			}
			continue
		}
		checkFile(t, m.dir, name, "input")
		put(t, m.dir, name, "edited")
		put(t, m.dir, "new-"+name, "output")
	}
	if err := m.sync(); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		for _, name := range names {
			checkFile(t, r.Dir(), name, "edited")
			checkFile(t, r.Dir(), "new-"+name, "output")
		}
	}
}

func TestMirrorRetainsOnlyUnreadableOutputs(t *testing.T) {
	r := testRoot(t)
	put(t, r.Dir(), "input", "unchanged")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m, err := newMirror(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(m.jobDir); err != nil {
			t.Error(err)
		}
	})
	put(t, m.dir, "published", "done")
	put(t, m.dir, ".local", "private")
	put(t, m.scratch, "profile", "private")
	if err := os.Mkdir(filepath.Join(m.dir, "out"), 0700); err != nil {
		t.Fatal(err)
	}
	const name = "out/report.txt"
	put(t, m.dir, name, "recover me")
	path := filepath.Join(m.dir, name)
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0200); err != nil {
			t.Fatal(err)
		}
	}
	// Windows and privileged test users may still be able to read a write-only file.
	if _, err := os.ReadFile(path); err == nil {
		m.job.root = m.job.root.WithAccessCheck(func(p string) error {
			if filepath.Base(p) == "report.txt" {
				return fs.ErrPermission
			}
			return nil
		})
	}
	finish := m.watch(cancel)
	err = finish()
	saved := filepath.Join(m.jobDir, "recovery")
	if !errors.Is(err, ErrIncompleteSync) || !strings.Contains(err.Error(), "report.txt") || !strings.Contains(err.Error(), "recovery") {
		t.Fatalf("missing recovery notice: %v", err)
	}
	missing(t, r.Dir(), name)
	checkFile(t, r.Dir(), "published", "done")
	missing(t, m.jobDir, "work")
	missing(t, m.jobDir, "scratch")
	missing(t, saved, "input")
	missing(t, saved, ".local")
	missing(t, saved, "published")
	if runtime.GOOS != "windows" {
		for file, mode := range map[string]fs.FileMode{saved: 0700, filepath.Join(saved, name): 0200} {
			if i, err := os.Stat(file); err != nil || i.Mode().Perm() != mode {
				t.Fatalf("unexpected recovery permissions for %s: %v, %v", file, i, err)
			}
		}
		if err := os.Chmod(filepath.Join(saved, name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	checkFile(t, saved, name, "recover me")
}

func TestMirrorRetriesTransientOutputPermissions(t *testing.T) {
	r := testRoot(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m, err := newMirror(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	put(t, m.dir, "output", "complete")
	first := true
	m.job.root = m.job.root.WithAccessCheck(func(path string) error {
		if first && filepath.Base(path) == "output" {
			first = false
			return fs.ErrPermission
		}
		return nil
	})
	finish := m.watch(cancel)
	if err := finish(); err != nil {
		t.Fatal(err)
	}
	checkFile(t, r.Dir(), "output", "complete")
	missing(t, filepath.Dir(m.jobDir), filepath.Base(m.jobDir))
}

func TestMirrorRecoveryRechecksAccessAndFileType(t *testing.T) {
	for _, scenario := range []string{"cancel", "revoke", "hard link"} {
		t.Run(scenario, func(t *testing.T) {
			r := testRoot(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			m, err := newMirror(ctx, r)
			if err != nil {
				t.Fatal(err)
			}
			put(t, m.dir, "result", "pending")
			if scenario == "hard link" {
				if err := os.Link(filepath.Join(m.dir, "result"), filepath.Join(m.dir, ".alias")); err != nil {
					t.Fatal(err)
				}
			}
			m.job.root = m.job.root.WithAccessCheck(func(p string) error {
				if filepath.Base(p) == "result" {
					return fs.ErrPermission
				}
				return nil
			})
			m.host.root = r.WithAccessCheck(func(p string) error {
				if filepath.Base(p) == "result" {
					switch scenario {
					case "cancel":
						cancel()
					case "revoke":
						return fs.ErrPermission
					}
				}
				return nil
			})
			finish := m.watch(cancel)
			err = finish()
			want := map[string]error{"cancel": context.Canceled, "revoke": fs.ErrPermission, "hard link": errExcluded}
			if !errors.Is(err, ErrIncompleteSync) || !errors.Is(err, want[scenario]) || strings.Contains(err.Error(), "inspect retained") {
				t.Fatalf("unexpected recovery result: %v", err)
			}
			missing(t, r.Dir(), "result")
			missing(t, filepath.Dir(m.jobDir), filepath.Base(m.jobDir))
		})
	}
}
