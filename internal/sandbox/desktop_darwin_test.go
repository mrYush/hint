package sandbox

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mrYush/hint/internal/tool"
	"golang.org/x/sys/unix"
)

const pcCaseSensitive = 11

func TestMacFUSEWorkspaceMount(t *testing.T) {
	requireDesktopMount(t)
	job := newDesktopTestJob(t)
	if helper := os.Getenv("HINT_TEST_MOUNT_HELPER"); helper != "" {
		if !filepath.IsAbs(helper) {
			t.Fatal("HINT_TEST_MOUNT_HELPER must be an absolute path")
		}
		job.helper = helper
	}
	if os.Getenv("HINT_TEST_MOUNT_TRACE") == "1" {
		job.env = append(job.env, "HINT_MOUNT_TRACE=1")
		job.mountStderr = os.Stderr
	}
	t.Logf("mount helper=%q options=%q", job.helper, job.opts)
	project := newMountTestProject(t)
	for _, name := range []string{"Allowed.txt", "Protected.txt"} {
		if err := os.WriteFile(filepath.Join(project, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := tool.NewRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	root = root.Deny(filepath.Join(project, "Protected.txt"))
	mountTestRoot(t, job, root, mountMarkerFile)
	sourceSensitive := volumeCaseSensitive(t, project)

	t.Run("CaseSensitivity", func(t *testing.T) {
		if mountedSensitive := volumeCaseSensitive(t, job.mount); mountedSensitive != sourceSensitive {
			t.Fatalf("mounted workspace case-sensitive = %t, source = %t", mountedSensitive, sourceSensitive)
		}
	})
	t.Run("AllowedCaseVariant", func(t *testing.T) {
		original, err := os.Stat(filepath.Join(job.mount, "Allowed.txt"))
		if err != nil {
			t.Fatal(err)
		}
		variant, err := os.Stat(filepath.Join(job.mount, "allowed.txt"))
		if sourceSensitive {
			if !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("case variant on a case-sensitive source: %v", err)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(original, variant) {
			t.Fatalf("case variants do not identify the same file: original=%+v variant=%+v", original.Sys(), variant.Sys())
		}
	})
	t.Run("DeniedCaseVariant", func(t *testing.T) {
		for _, name := range []string{"Protected.txt", "protected.txt"} {
			if _, err := os.Stat(filepath.Join(job.mount, name)); err == nil {
				t.Errorf("denied file %q is visible", name)
			}
		}
	})
	t.Run("Write", func(t *testing.T) {
		name := filepath.Join(job.mount, "created.txt")
		if err := os.WriteFile(name, []byte("created"), 0600); err != nil {
			data, readErr := os.ReadFile(filepath.Join(project, "created.txt"))
			t.Fatalf("mounted write: %v; host content %q, read error %v", err, data, readErr)
		}
		data, err := os.ReadFile(filepath.Join(project, "created.txt"))
		if err != nil || string(data) != "created" {
			t.Fatalf("host read after mounted write: %q, %v", data, err)
		}
	})
	t.Run("HostWrite", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			file   string
			lookup bool
		}{
			{"WithLookup", "host-created-with-lookup.txt", true},
			{"WithoutLookup", "host-created-without-lookup.txt", false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				name := filepath.Join(job.mount, tc.file)
				hostName := filepath.Join(project, tc.file)
				if tc.lookup {
					_, err := os.ReadFile(name)
					t.Logf("%s initial lookup file=%q error=%v", time.Now().UTC().Format(time.RFC3339Nano), tc.file, err)
					if !errors.Is(err, fs.ErrNotExist) {
						t.Fatalf("initial lookup: %v", err)
					}
				}
				if err := os.WriteFile(hostName, []byte("host"), 0600); err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(hostName)
				if err != nil || string(data) != "host" {
					t.Fatalf("host read after host write: %q, %v", data, err)
				}
				t.Logf("%s host write verified file=%q prior_lookup=%t", time.Now().UTC().Format(time.RFC3339Nano), tc.file, tc.lookup)
				started := time.Now()
				for attempt := 1; ; attempt++ {
					data, err := os.ReadFile(name)
					t.Logf("%s mounted read file=%q attempt=%d elapsed=%s bytes=%d error=%v", time.Now().UTC().Format(time.RFC3339Nano), tc.file, attempt, time.Since(started), len(data), err)
					if err == nil && string(data) == "host" {
						break
					}
					if time.Since(started) >= 2*time.Second {
						t.Fatalf("host write is not visible through the mount: %q, %v", data, err)
					}
					time.Sleep(25 * time.Millisecond)
				}
			})
		}
	})
}

func volumeCaseSensitive(t *testing.T, path string) bool {
	t.Helper()
	value, err := unix.Pathconf(path, pcCaseSensitive)
	if err != nil {
		t.Fatal(err)
	}
	return value != 0
}
