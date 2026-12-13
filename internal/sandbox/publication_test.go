//go:build (darwin && !ios) || windows || (linux && !android)

package sandbox

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestMirrorRetriesRenameBetweenScanAndTransfer(t *testing.T) {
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
			// A compiler finishes its atomic save just as publication starts.
			to.root = to.root.WithAccessCheck(func(path string) error {
				if filepath.Base(path) == "program.tmp" {
					return os.Rename(filepath.Join(src, "program.tmp"), filepath.Join(src, "program"))
				}
				return nil
			})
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
	if err = transfer(m.job, m.host, "program", old, old); !onlyUnstable(err) {
		t.Fatalf("expected a rescan after a private file changed permissions: %v", err)
	}
	m.job.root = m.job.root.WithAccessCheck(func(string) error {
		return errors.Join(fs.ErrNotExist, fs.ErrPermission)
	})
	if err = transfer(m.job, m.host, "program", old, old); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("lost the permission error: %v", err)
	}
	checkFile(t, r.Dir(), "program", "original")
	// Losing the destination must still stop publication.
	m.job.root = m.job.root.WithAccessCheck(nil)
	if err = os.Remove(filepath.Join(r.Dir(), "program")); err != nil {
		t.Fatal(err)
	}
	if err = transfer(m.job, m.host, "program", old, old); !errors.Is(err, fs.ErrNotExist) || onlyUnstable(err) {
		t.Fatalf("expected a missing destination error: %v", err)
	}
}
