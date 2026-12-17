//go:build linux && !android

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mrYush/hint/internal/tool"
	"golang.org/x/sys/unix"
)

func TestMirrorLinuxFutureModificationTime(t *testing.T) {
	r := testRoot(t)
	put(t, r.Dir(), "source", "initial")
	source := filepath.Join(r.Dir(), "source")
	stamp := time.Date(2300, 1, 1, 0, 0, 0, 0, time.UTC)
	ts, err := unix.TimeToTimespec(stamp)
	if errors.Is(err, unix.ERANGE) {
		t.Skip("platform cannot represent this timestamp")
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.UtimesNanoAt(unix.AT_FDCWD, source, []unix.Timespec{ts, ts}, 0); err != nil {
		t.Fatal(err)
	}
	checkMirrorStoredTime(t, r, stamp)
}

func TestStampAtPrecisionDistinguishesRoundingFromDateLimits(t *testing.T) {
	lo := time.Unix(1600000000, 0).UTC()
	hi := lo.Add(10 * time.Second)
	const tick = 2 * time.Second
	for _, tc := range []struct {
		name      string
		requested time.Time
		stored    time.Time
		rangeErr  bool
	}{
		{"round down", lo.Add(time.Millisecond), lo, false},
		{"round up", hi.Add(-time.Millisecond), hi, false},
		{"exact upper limit", hi, hi, false},
		{"just below minimum", lo.Add(-time.Millisecond), lo, true},
		{"just above maximum", hi.Add(time.Millisecond), hi, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var onDisk time.Time
			got, err := stampAtPrecision(tc.requested, func(ts fileTime) (fileTime, error) {
				onDisk = ts.Round(tick)
				if onDisk.Before(lo) {
					onDisk = lo
				}
				if onDisk.After(hi) {
					onDisk = hi
				}
				return onDisk, nil
			})
			if !got.Equal(tc.stored) || !onDisk.Equal(tc.stored) || errors.Is(err, errTimeRange) != tc.rangeErr || (err != nil) != tc.rangeErr {
				t.Fatalf("got %v, on disk %v, err %v", got, onDisk, err)
			}
		})
	}
}

func TestStampAtPrecisionNearRejectingLimit(t *testing.T) {
	lo := time.Unix(1600000000, 0).UTC()
	hi := lo.Add(10 * time.Second)
	for _, tc := range []struct {
		name      string
		requested time.Time
		want      time.Time
		tick      time.Duration
		roundUp   bool
	}{
		{"two-second tick at upper limit", hi.Add(-500 * time.Millisecond), hi.Add(-2 * time.Second), 2 * time.Second, false},
		{"millisecond tick at upper limit", hi.Add(-time.Microsecond), hi.Add(-time.Millisecond), time.Millisecond, false},
		{"millisecond tick at lower limit", lo.Add(time.Microsecond), lo.Add(time.Millisecond), time.Millisecond, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var onDisk time.Time
			got, err := stampAtPrecision(tc.requested, func(ts fileTime) (fileTime, error) {
				if ts.Before(lo) || ts.After(hi) {
					return onDisk, unix.ERANGE
				}
				if tc.roundUp {
					ts = ts.Add(tc.tick - time.Nanosecond)
				}
				onDisk = ts.Truncate(tc.tick)
				return onDisk, nil
			})
			if err != nil || !got.Equal(tc.want) || !onDisk.Equal(tc.want) {
				t.Fatalf("got %v, on disk %v, want %v: %v", got, onDisk, tc.want, err)
			}
		})
	}
}

func TestStampAtPrecisionPropagatesProbeIOError(t *testing.T) {
	stored := time.Unix(1600000000, 0).UTC()
	requested := stored.Add(time.Millisecond)
	_, err := stampAtPrecision(requested, func(ts fileTime) (fileTime, error) {
		if ts.Equal(requested) {
			return stored, nil
		}
		return stored, unix.EIO
	})
	if !errors.Is(err, unix.EIO) {
		t.Fatalf("expected probe I/O error, got %v", err)
	}
}

// A tmpfs source can store dates beyond the range of an ext4 destination.
func TestMirrorLinuxRejectsClampedTime(t *testing.T) {
	r := testRoot(t)
	const old = "original"
	stamp := time.Unix(1600000000, 0)
	target := time.Date(2500, 1, 1, 0, 0, 0, 0, time.UTC)
	ts, err := unix.TimeToTimespec(target)
	if errors.Is(err, unix.ERANGE) {
		t.Skip("platform cannot represent the test timestamp")
	}
	if err != nil {
		t.Fatal(err)
	}
	setFuture := func(path string) time.Time {
		t.Helper()
		if err := unix.UtimesNanoAt(unix.AT_FDCWD, path, []unix.Timespec{ts, ts}, 0); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.ModTime().UTC()
	}

	put(t, r.Dir(), ".range-check", "")
	clamped := setFuture(filepath.Join(r.Dir(), ".range-check"))
	if clamped.Equal(target) {
		t.Skip("destination can store this timestamp")
	}
	scratch, err := os.MkdirTemp("/dev/shm", "hint-mtime-test-")
	if err != nil {
		t.Skipf("tmpfs fixture unavailable: %v", err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(scratch); err != nil {
			t.Error(err)
		}
	})
	probeDir := t.TempDir()
	t.Setenv("TMPDIR", scratch)
	for _, change := range []string{"touch", "touch in read-only directory", "touch without probe", "replace", "create"} {
		t.Run(change, func(t *testing.T) {
			const name = "out"
			if change != "create" {
				put(t, r.Dir(), name, old)
				touchFile(t, r.Dir(), name, stamp)
				t.Cleanup(func() {
					if err := os.Remove(filepath.Join(r.Dir(), name)); err != nil {
						t.Error(err)
					}
				})
			}
			m := startTestMirror(t, r)
			if change == "replace" || change == "create" {
				put(t, m.dir, name, "new")
			}
			if !setFuture(filepath.Join(m.dir, name)).Equal(target) {
				t.Skip("source filesystem cannot store this timestamp")
			}
			switch change {
			case "touch in read-only directory":
				makeDirReadOnly(t, r.Dir())
				t.Setenv("TMPDIR", probeDir)
			case "touch without probe":
				if os.Geteuid() == 0 {
					t.Skip("requires directory permissions to be enforced")
				}
				makeDirReadOnly(t, r.Dir())
			}
			expectedTime := stamp
			err := m.sync()
			if change == "touch without probe" {
				if !errors.Is(err, os.ErrPermission) || errors.Is(err, errTimeRange) {
					t.Fatalf("expected an unavailable probe, got %v", err)
				}
				expectedTime = clamped
			} else if !errors.Is(err, errTimeRange) {
				t.Fatalf("expected destination range error, got %v", err)
			}
			if change == "create" {
				missing(t, r.Dir(), name)
				return
			}
			checkFile(t, r.Dir(), name, old)
			info, err := os.Stat(filepath.Join(r.Dir(), name))
			if err != nil || !info.ModTime().Equal(expectedTime) {
				t.Fatalf("after failed synchronization: got %v (%v), want mtime %v", info, err, expectedTime)
			}
		})
	}
}

// Keep the test directory removable even when synchronization fails.
func makeDirReadOnly(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(path, 0700); err != nil {
			t.Error(err)
		}
	})
}

func TestMirrorTimeProbeInReadOnlyDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("requires directory permissions to be enforced")
	}
	r := testRoot(t)
	dir := filepath.Join(r.Dir(), "src")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "source", "original")
	m := startTestMirror(t, r)
	makeDirReadOnly(t, dir)
	requested := time.Unix(1600000000, 0).UTC()
	probe := func() (fileTime, error) {
		return m.host.probeModTime("src/source", requested)
	}
	temp := t.TempDir()
	// The ancestor probe must succeed even without an available temporary directory.
	t.Setenv("TMPDIR", filepath.Join(r.Dir(), "missing"))
	if got, err := probe(); err != nil || !got.Equal(requested) {
		t.Fatalf("probe in writable ancestor: got %v, want %v: %v", got, requested, err)
	}
	makeDirReadOnly(t, r.Dir())
	t.Setenv("TMPDIR", temp)
	if got, err := probe(); err != nil || !got.Equal(requested) {
		t.Fatalf("probe in same-volume temporary directory: got %v, want %v: %v", got, requested, err)
	}
	if entries, err := os.ReadDir(temp); err != nil || len(entries) != 0 {
		t.Fatalf("temporary directory after probe: %v, %v", entries, err)
	}
	t.Run("different volume", func(t *testing.T) {
		var tempStat, projectStat unix.Stat_t
		if err := unix.Stat("/dev/shm", &tempStat); err != nil {
			t.Skipf("tmpfs fixture unavailable: %v", err)
		}
		if err := unix.Stat(r.Dir(), &projectStat); err != nil {
			t.Fatal(err)
		}
		if tempStat.Dev == projectStat.Dev {
			t.Skip("temporary and project directories must be on different volumes")
		}
		t.Setenv("TMPDIR", "/dev/shm")
		if _, err := probe(); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("expected a same-volume probe to be unavailable, got %v", err)
		}
	})
}

func TestMirrorTouchDuringTimestampReadback(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("requires directory permissions to be enforced")
	}
	for _, location := range []string{"sibling", "ancestor", "temporary directory", "unavailable"} {
		t.Run(location, func(t *testing.T) {
			r := testRoot(t)
			dir := filepath.Join(r.Dir(), "src")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			const rel = "src/input"
			put(t, r.Dir(), rel, "source")
			initial := time.Unix(1600000000, 0).UTC()
			touchFile(t, r.Dir(), rel, initial)
			m := startTestMirror(t, r)
			old := m.base[rel].host
			want := old
			want.Modified = initial.Add(time.Hour)
			editor := want.Modified.Add(time.Minute)
			if location != "sibling" {
				makeDirReadOnly(t, dir)
			}
			if location == "temporary directory" || location == "unavailable" {
				makeDirReadOnly(t, r.Dir())
			}
			temp := t.TempDir()
			if location != "temporary directory" {
				temp = filepath.Join(temp, "missing")
			}
			t.Setenv("TMPDIR", temp)
			// Schedule the editor's touch between the timestamp syscall and its readback.
			_, err := m.host.updateModTime(rel, want, old, func(f *os.File, ts fileTime) (os.FileInfo, error) {
				if err := setFileModTime(f, ts); err != nil {
					t.Fatal(err)
				}
				touchFile(t, r.Dir(), rel, editor)
				return f.Stat()
			})
			info, statErr := os.Stat(filepath.Join(r.Dir(), rel))
			if statErr != nil {
				t.Fatal(statErr)
			}
			if !info.ModTime().Equal(editor) {
				t.Fatalf("editor timestamp %v became %v: %v", editor, info.ModTime(), err)
			}
			if location == "unavailable" {
				if !errors.Is(err, os.ErrNotExist) || errors.Is(err, errTimeRange) {
					t.Fatalf("expected the probe error, got %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "conflict") || errors.Is(err, errTimeRange) {
				t.Fatalf("expected a timestamp conflict, got %v", err)
			}
		})
	}
}

func TestMirrorLinuxExchangeFallback(t *testing.T) {
	// Override only the exchange syscall; all publication and recovery use the filesystem.
	for _, tc := range []struct {
		name        string
		syscallErr  error
		editorSaved bool
		wantContent string
	}{
		{"publish edit", unix.EINVAL, false, "job"},
		{"preserve editor save", unix.EINVAL, true, "editor"},
		{"propagate permission error", unix.EACCES, false, "initial"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := testRoot(t)
			put(t, r.Dir(), "notes", "initial")
			m, err := newMirror(t.Context(), r)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := m.close(); err != nil {
					t.Error(err)
				}
			}()
			put(t, m.dir, "notes", "job")
			original := renameat2
			t.Cleanup(func() { renameat2 = original })
			calls := 0
			renameat2 = func(from int, name string, to int, backup string, flags uint) error {
				calls++
				if from != to || name != "notes" || !strings.HasPrefix(backup, ".hint-recovery-") || flags != unix.RENAME_EXCHANGE {
					t.Fatalf("unexpected exchange of %q and %q with flags %d", name, backup, flags)
				}
				if tc.editorSaved {
					put(t, r.Dir(), name, "editor")
				}
				return tc.syscallErr
			}
			err = m.sync()
			switch {
			case tc.editorSaved:
				if err == nil || !strings.Contains(err.Error(), "conflict") {
					t.Fatalf("expected a publication conflict, got %v", err)
				}
			case errors.Is(tc.syscallErr, unix.EACCES):
				if !errors.Is(err, unix.EACCES) {
					t.Fatalf("expected permission error, got %v", err)
				}
			case err != nil:
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("expected one exchange attempt, got %d", calls)
			}
			checkFile(t, r.Dir(), "notes", tc.wantContent)
			if entries, err := os.ReadDir(r.Dir()); err != nil || len(entries) != 1 {
				t.Fatalf("unexpected files after publication: %v, %v", entries, err)
			}
		})
	}
}

func TestLandlockPolicy(t *testing.T) {
	t.Parallel()
	for _, abi := range []uintptr{1, 2, 3, 4, 5, 6, 9} {
		p, size := landlockPolicy(abi)
		if p.Handled_access_fs&unix.LANDLOCK_ACCESS_FS_WRITE_FILE == 0 ||
			(p.Handled_access_fs&unix.LANDLOCK_ACCESS_FS_REFER != 0) != (abi >= 2) ||
			(p.Handled_access_fs&unix.LANDLOCK_ACCESS_FS_TRUNCATE != 0) != (abi >= 3) {
			t.Errorf("ABI %d: unexpected filesystem policy %+v", abi, p)
		}
		var network, scope uint64
		want := uintptr(8)
		if abi >= 4 {
			network = unix.LANDLOCK_ACCESS_NET_BIND_TCP | unix.LANDLOCK_ACCESS_NET_CONNECT_TCP
			want = 16
		}
		if abi >= 6 {
			scope = unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET | unix.LANDLOCK_SCOPE_SIGNAL
			want = 24
		}
		if size != want || p.Handled_access_net != network || p.Scoped != scope {
			t.Errorf("ABI %d: unexpected size %d or policy %+v", abi, size, p)
		}
	}
}

func TestBubblewrapRefusesUnverifiedPolicy(t *testing.T) {
	t.Parallel()
	// A zero exit status alone is not evidence that the kernel stage ran.
	for _, path := range []string{"/usr/bin/true", filepath.Join(t.TempDir(), "missing")} {
		cmd, cleanup, err := bubblewrap(t.Context(), path, tool.Root{}, "exit 0")
		if err == nil || cmd != nil || cleanup != nil || !strings.Contains(err.Error(), "command did not start") {
			t.Fatalf("unexpected result for %q: %v", path, err)
		}
	}
}

func TestBubblewrapFixture(t *testing.T) {
	executable := os.Getenv("HINT_TEST_BWRAP")
	if executable == "" {
		t.Skip("set HINT_TEST_BWRAP to run the native Linux acceptance fixture")
	}
	status := Status()
	t.Log(status)
	if !strings.Contains(status, "Landlock ABI") || !strings.Contains(status, "without undo") {
		t.Fatalf("expected kernel and publication details in sandbox status: %s", status)
	}
	parent := t.TempDir()
	project := filepath.Join(parent, "project")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := tool.NewRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := os.WriteFile(filepath.Join(project, "main.c"), []byte("int main(void) { return 0; }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	root = root.Deny(filepath.Join(project, "secret"))
	if err := os.WriteFile(filepath.Join(project, "secret"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
	}()
	port := listener.Addr().(*net.TCPAddr).Port
	if err := os.WriteFile(filepath.Join(parent, "private.txt"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd, cleanup, err := bubblewrap(ctx, executable, root, fmt.Sprintf(`set -eu
 test ! -r secret
 test ! -r %q
 if sh -c 'echo x > ../outside'; then exit 9; fi
 if bash -c 'echo x >/dev/tcp/127.0.0.1/%d'; then exit 10; fi
 test ! -d /run
 test ! -r /etc/passwd
 test ! -e /sys/class/net
 sh -c 'test ! -r secret && cc main.c -o result'
 ./result
 echo success`, filepath.Join(parent, "private.txt"), port))
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.CombinedOutput()
	err = errors.Join(err, cleanup())
	if err != nil || !strings.Contains(string(out), "success") {
		t.Fatalf("fixture: %v: %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(parent, "outside")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("outside write", err)
	}
	if _, err := os.Stat(filepath.Join(project, "result")); err != nil {
		t.Fatal(err)
	}
}

func TestBubblewrapCancelReapsDetachedChild(t *testing.T) {
	executable := os.Getenv("HINT_TEST_BWRAP")
	if executable == "" {
		t.Skip("set HINT_TEST_BWRAP to run the native Linux acceptance fixture")
	}
	root, err := tool.NewRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd, cleanup, err := bubblewrap(ctx, executable, root, `setsid sh -c 'echo ready > started; sleep 1; echo survived > leaked' & wait`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cleanup(); !errors.Is(err, context.Canceled) || !errors.Is(err, ErrIncompleteSync) {
			t.Errorf("expected interrupted synchronization on cancellation, got %v", err)
		}
	}()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(root.Dir(), "started")); err == nil {
			break
		}
		if ctx.Err() != nil {
			_ = cmd.Wait()
			t.Fatal(ctx.Err())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := cmd.Wait(); err == nil {
		t.Fatal("canceled job succeeded")
	}
	// A canceled exchange has stopped importing changes. Check the actual
	// private directory before cleanup so cancellation cannot mask a survivor.
	var jobDir string
	for i, arg := range cmd.Args {
		if arg == "--bind" && i+2 < len(cmd.Args) && cmd.Args[i+2] == "/workspace" {
			jobDir = cmd.Args[i+1]
			break
		}
	}
	if jobDir == "" {
		t.Fatal("missing job mount")
	}
	if _, err := os.Stat(filepath.Join(jobDir, "started")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(jobDir, "leaked")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("descendant survived", err)
	}
}

func BenchmarkOfflineShell(b *testing.B) {
	executable := os.Getenv("HINT_TEST_BWRAP")
	if executable == "" {
		b.Skip("set HINT_TEST_BWRAP to measure an actual backend")
	}
	root, err := tool.NewRoot(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			b.Error(err)
		}
	}()
	for _, mode := range []string{"host", "sandbox"} {
		b.Run(mode, func(b *testing.B) {
			for b.Loop() {
				if mode == "host" {
					cmd := exec.CommandContext(b.Context(), "/bin/bash", "-c", "true")
					cmd.Dir = root.Dir()
					if err := cmd.Run(); err != nil {
						b.Fatal(err)
					}
					continue
				}
				cmd, cleanup, err := bubblewrap(b.Context(), executable, root, "true")
				if err != nil {
					b.Fatal(err)
				}
				if err := errors.Join(cmd.Run(), cleanup()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
