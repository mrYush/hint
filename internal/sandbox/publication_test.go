//go:build (darwin && !ios) || windows || (linux && !android)

package sandbox

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMirrorPreservesDestinationPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX permission bits")
	}
	for _, mode := range []fs.FileMode{0664, 0650} {
		t.Run(mode.String(), func(t *testing.T) {
			r := testRoot(t)
			put(t, r.Dir(), "shared", "initial")
			path := filepath.Join(r.Dir(), "shared")
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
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
			put(t, m.dir, "shared", "edited")
			if err := m.sync(); err != nil {
				t.Fatal(err)
			}
			checkFile(t, r.Dir(), "shared", "edited")
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != mode {
				t.Fatalf("published mode %o, want %o", got, mode)
			}
			// A later chmod on the destination must survive a conflicting publication.
			put(t, m.dir, "shared", "second edit")
			m.host.root = r.WithAccessCheck(func(abs string) error {
				if abs != path {
					return nil
				}
				stages, err := filepath.Glob(filepath.Join(r.Dir(), ".hint-transfer-*"))
				if err != nil || len(stages) == 0 {
					return err
				}
				return os.Chmod(path, mode&^0070)
			})
			if err := m.sync(); err == nil || !strings.Contains(err.Error(), "conflict") {
				t.Fatalf("expected a conflict after permissions changed, got %v", err)
			}
			checkFile(t, r.Dir(), "shared", "edited")
			info, err = os.Stat(path)
			if err != nil || info.Mode().Perm() != mode&^0070 {
				t.Fatalf("expected the editor's permissions, got %v (%v)", info, err)
			}
		})
	}
}

func TestMirrorRenameBeforeFirstHandleCheck(t *testing.T) {
	for _, action := range []string{"rename", "replace", "hard link"} {
		t.Run(action, func(t *testing.T) {
			r := testRoot(t)
			put(t, r.Dir(), "src.go", "first")
			m, err := newMirror(t.Context(), r)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := m.close(); err != nil {
					t.Error(err)
				}
			}()
			// Pause after opening the entry, before the first identity lookup.
			f, err := m.host.anchor.OpenFile("src.go", os.O_RDONLY|safeOpenFlags, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := f.Close(); err != nil {
					t.Error(err)
				}
			}()
			if action == "hard link" {
				if err := m.host.anchor.Link("src.go", ".alias"); err != nil {
					t.Fatal(err)
				}
				if _, err := m.host.checkHandle(f, "src.go"); !onlyError(err, errExcluded) {
					t.Fatalf("expected a stable exclusion, got %v", err)
				}
				return
			}
			if err := m.host.anchor.Rename("src.go", ".previous"); err != nil {
				t.Fatal(err)
			}
			if action == "replace" {
				put(t, r.Dir(), "src.go", "latest")
			}
			if _, err := m.host.checkHandle(f, "src.go"); !onlyUnstable(err) {
				t.Fatalf("expected a rescan of the renamed file, got %v", err)
			}
		})
	}
}

func TestMirrorEditorSaveDuringInitialRead(t *testing.T) {
	r := testRoot(t)
	put(t, r.Dir(), "src.go", "first")
	put(t, r.Dir(), ".new", "latest")
	checks := 0
	r = r.WithAccessCheck(func(path string) error {
		if filepath.Base(path) == "src.go" {
			checks++
			// The second check runs with the original file already open.
			if checks == 2 {
				if runtime.GOOS == "windows" {
					// Windows may refuse to replace an open destination.
					if err := os.Rename(path, filepath.Join(r.Dir(), ".backup")); err != nil {
						return err
					}
				}
				return os.Rename(filepath.Join(r.Dir(), ".new"), path)
			}
		}
		return nil
	})
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	}()
	checkFile(t, r.Dir(), "src.go", "latest")
	checkFile(t, m.dir, "src.go", "latest")
}

func TestMirrorRetriesRenameDuringTransfer(t *testing.T) {
	testMirrorSourceRename(t, true)
}

func TestMirrorRetriesRenameBetweenScanAndTransfer(t *testing.T) {
	testMirrorSourceRename(t, false)
}

func testMirrorSourceRename(t *testing.T, afterOpen bool) {
	t.Helper()
	for _, direction := range []string{"job-to-host", "host-to-job"} {
		t.Run(direction, func(t *testing.T) {
			m, err := newMirror(t.Context(), testRoot(t))
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := m.close(); err != nil {
					t.Error(err)
				}
			}()
			from, to := m.job, m.host
			if direction == "host-to-job" {
				from, to = to, from
			}
			src, dst := from.root.Dir(), to.root.Dir()
			put(t, src, "program.tmp", "complete")
			// The initial scan checks the path three times. The next two
			// checks resolve the source and verify the newly opened handle.
			renameAt := 4
			if afterOpen {
				renameAt++
			}
			checks := 0
			from.root = from.root.WithAccessCheck(func(path string) error {
				if filepath.Base(path) == "program.tmp" {
					checks++
					if checks == renameAt {
						return os.Rename(path, filepath.Join(src, "program"))
					}
				}
				return nil
			})
			if err := m.syncPass(); !onlyUnstable(err) {
				t.Fatalf("the running command would stop instead of retrying: %v", err)
			}
			if files, err := os.ReadDir(dst); err != nil || len(files) != 0 {
				t.Fatalf("stale or staged output after rename: %v, %v", files, err)
			}
			if err = m.sync(); err != nil {
				t.Fatal(err)
			}
			checkFile(t, dst, "program", "complete")
			if files, err := os.ReadDir(dst); err != nil || len(files) != 1 {
				t.Fatalf("unexpected files after retry: %v, %v", files, err)
			}
		})
	}
}

func TestMirrorMissingSourceDoesNotMaskOtherErrors(t *testing.T) {
	r := testRoot(t)
	put(t, r.Dir(), "program", "original")
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	}()
	old := m.base["program"]
	m.job.root = m.job.root.WithAccessCheck(func(string) error {
		return fs.ErrPermission
	})
	if _, err = transfer(m.job, m.host, "program", old.jobVersion(), old.host); !onlyUnstable(err) {
		t.Fatalf("expected a rescan after a private file changed permissions: %v", err)
	}
	m.job.root = m.job.root.WithAccessCheck(func(string) error {
		return errors.Join(fs.ErrNotExist, fs.ErrPermission)
	})
	if _, err = transfer(m.job, m.host, "program", old.jobVersion(), old.host); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("lost the permission error: %v", err)
	}
	checkFile(t, r.Dir(), "program", "original")
	// Losing the destination must still stop publication.
	m.job.root = m.job.root.WithAccessCheck(nil)
	if err = os.Remove(filepath.Join(r.Dir(), "program")); err != nil {
		t.Fatal(err)
	}
	if _, err = transfer(m.job, m.host, "program", old.jobVersion(), old.host); !errors.Is(err, fs.ErrNotExist) || onlyUnstable(err) {
		t.Fatalf("expected a missing destination error: %v", err)
	}
}
