package sandbox

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mrYush/hint/internal/processtree"
	"github.com/mrYush/hint/internal/tool"
	"golang.org/x/sys/windows"
)

// mountTestWorkspace creates the root used by the Windows mount control test.
func mountTestWorkspace(t *testing.T, job desktopJob, project, name string) context.Context {
	t.Helper()
	root, err := tool.NewRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	return mountTestRoot(t, job, root, name)
}

// TestWinFspAppContainerControl compares identical inputs under the same package SID.
func TestWinFspAppContainerControl(t *testing.T) {
	requireDesktopMount(t)
	job := newDesktopTestJob(t)
	project := newMountTestProject(t)
	probe := filepath.Join(project, "control.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", probe, "../../cmd/hint/testdata/shellprobe")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build control executable: %v\n%s", err, out)
	}
	ntfs := newNTFSControlDir(t, job)
	// New files inherit the control directory's ACL. The mount's backing directory stays private.
	if err := os.CopyFS(ntfs, os.DirFS(project)); err != nil {
		t.Fatal(err)
	}
	drive := job.mount + `\`
	check := func(t *testing.T, ctx context.Context, dir, prefix string) {
		t.Helper()
		for _, c := range []struct{ name, script, want string }{
			{"read", `type "` + prefix + mountMarkerFile + `"`, mountMarkerText},
			{"start-child", `"` + prefix + `control.exe" ping`, "child-ok"},
		} {
			t.Run(c.name, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
				defer cancel()
				cmd, finish, err := job.shell(ctx, c.script)
				if err != nil {
					t.Fatal(err)
				}
				cleanupDesktop(t, finish)
				if len(cmd.Args) != 5 || cmd.Args[3] != drive {
					t.Fatal("unexpected AppContainer launcher arguments")
				}
				cmd.Args[3] = dir
				var stdout, stderr bytes.Buffer
				cmd.Stdout, cmd.Stderr = &stdout, &stderr
				cmd.WaitDelay = 2 * time.Second
				if err := processtree.Run(cmd); err != nil || strings.TrimSpace(stdout.String()) != c.want {
					t.Fatalf("AppContainer cmd in %s, script %q: %v, stdout %q, stderr %q", dir, c.script, err, stdout.String(), stderr.String())
				}
			})
		}
	}
	t.Run("ntfs-cwd-ntfs", func(t *testing.T) { check(t, t.Context(), ntfs, `.\`) })
	ctx := mountTestWorkspace(t, job, project, filepath.Base(probe))
	for _, c := range []struct{ name, dir, prefix string }{
		{"winfsp-cwd-winfsp", drive, `.\`},
		{"ntfs-cwd-winfsp", ntfs, drive},
		{"winfsp-cwd-ntfs", drive, ntfs + `\`},
	} {
		t.Run(c.name, func(t *testing.T) { check(t, ctx, c.dir, c.prefix) })
	}
}

// newNTFSControlDir creates the reference directory with inheritable access for this job.
func newNTFSControlDir(t *testing.T, job desktopJob) string {
	t.Helper()
	dir := t.TempDir()
	f, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var fsName [windows.MAX_PATH + 1]uint16
	err = windows.GetVolumeInformationByHandle(windows.Handle(f.Fd()), nil, 0, nil, nil, nil, &fsName[0], uint32(len(fsName)))
	if err := errors.Join(err, f.Close()); err != nil {
		t.Fatalf("identify filesystem for %s: %v", dir, err)
	}
	if name := windows.UTF16ToString(fsName[:]); !strings.EqualFold(name, "NTFS") {
		t.Fatalf("control directory %s is on %s; select an NTFS temporary directory", dir, name)
	}
	launcher, finish, err := job.shell(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	cleanupDesktop(t, finish)
	if len(launcher.Args) != 5 || launcher.Args[1] != "run" {
		t.Fatal("expected AppContainer launcher with a package SID")
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	acl := "*" + launcher.Args[2] + ":(OI)(CI)RX"
	cmd := exec.CommandContext(t.Context(), filepath.Join(system, "icacls.exe"), dir, "/grant", acl)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("grant package SID read and execute on %s: %v\n%s", dir, err, out)
	}
	return dir
}
