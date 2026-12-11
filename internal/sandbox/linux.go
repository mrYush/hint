//go:build linux

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/mrYush/hint/internal/tool"
	"golang.org/x/sys/unix"
)

// command uses a fixed system executable; the working tree cannot select the backend.
func command(ctx context.Context, root tool.Root, script string) (*exec.Cmd, func() error, error) {
	return bubblewrap(ctx, "/usr/bin/bwrap", root, script)
}

func bubblewrap(ctx context.Context, executable string, root tool.Root, script string) (*exec.Cmd, func() error, error) {
	if _, err := exec.LookPath(executable); err != nil {
		return nil, nil, unavailable("install bubblewrap on the core host")
	}
	mount, cleanup, err := prepareView(ctx, root)
	if err != nil {
		return nil, nil, err
	}
	args := []string{"--die-with-parent", "--new-session", "--unshare-user", "--unshare-ipc", "--unshare-pid", "--unshare-net", "--unshare-uts", "--cap-drop", "ALL", "--clearenv"}
	// Expose the distribution's runtime and compiler, excluding local state, services and homes.
	for _, p := range []string{"/etc/alternatives", "/usr/bin", "/usr/lib", "/usr/lib64", "/usr/libexec", "/usr/include", "/usr/share", "/usr/local/go", "/bin", "/lib", "/lib64"} {
		args = append(args, "--ro-bind-try", p, p)
	}
	args = append(args, "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--dir", "/tmp/home", "--bind", mount, "/workspace", "--chdir", "/workspace", "--setenv", "PATH", "/usr/local/go/bin:/usr/bin:/bin", "--setenv", "HOME", "/tmp/home", "--setenv", "TMPDIR", "/tmp", "--setenv", "LANG", "C", "--remount-ro", "/", "--")
	shell := "/bin/bash"
	if _, err := os.Stat(shell); errors.Is(err, os.ErrNotExist) {
		shell = "/bin/sh"
	}
	args = append(args, shell, "-c", script)
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd, cleanup, nil
}

// Status describes runtime dependencies without mounting a workspace.
func Status() string {
	docker := "Docker VM configured; checked at launch."
	if err := dockerDependencies(); err != nil {
		docker = "Docker VM: " + err.Error()
	}
	if _, err := exec.LookPath("/usr/bin/bwrap"); err != nil {
		return "Shell sandbox unavailable: install bubblewrap on the core host. " + docker
	}
	if _, err := exec.LookPath(fuseHelper); err != nil {
		return "Shell sandbox unavailable: install FUSE 3 on the core host. " + docker
	}
	if err := syscall.Access("/dev/fuse", unix.R_OK|unix.W_OK); err != nil {
		return "Shell sandbox unavailable: FUSE access is required on the core host. " + docker
	}
	return "Linux bubblewrap and FUSE present. Network off. Workspace enforcement is checked at launch. " + docker
}

// projectAllowed refuses broad machine roots and private user stores while accepting project volumes.
func projectAllowed(project, home string) bool {
	inside := func(parent, child string) bool {
		rel, err := filepath.Rel(parent, child)
		return err == nil && filepath.IsLocal(rel)
	}
	if inside(project, home) || project == "/tmp" || project == "/var/tmp" {
		return false
	}
	for _, system := range []string{"/etc", "/proc", "/sys", "/dev", "/run", "/usr", "/lib", "/lib64", "/bin", "/sbin", "/boot", "/var/lib", "/var/run", "/var/log", "/var/cache"} {
		if inside(system, project) || inside(project, system) {
			return false
		}
	}
	if inside(home, project) {
		rel, err := filepath.Rel(home, project)
		if err != nil || strings.HasPrefix(rel, ".") {
			return false
		}
	}
	return true
}

func prepareView(ctx context.Context, root tool.Root) (string, func() error, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", nil, fmt.Errorf("sandbox: locate user home: %w", err)
	}
	// Broad roots can contain credentials that are not recognizable by filename.
	project := root.Dir()
	if !projectAllowed(project, home) {
		return "", nil, unavailable("select a project outside home, system and credential-store roots")
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	dir, err := root.Open(project)
	if err != nil {
		return "", nil, fmt.Errorf("sandbox: open workspace: %w", err)
	}
	mount, err := os.MkdirTemp("/tmp", "hint-shell-")
	if err != nil {
		return "", nil, errors.Join(err, dir.Close())
	}
	n := &viewNode{view: &view{root: root, dir: dir}, rel: "."}
	unmount, err := mountView(ctx, mount, n)
	if err != nil {
		return "", nil, errors.Join(fmt.Errorf("sandbox unavailable; command did not start: mount workspace (requires FUSE): %w", err), dir.Close(), os.Remove(mount))
	}
	cleanup := func() error {
		if err := unmount(); err != nil {
			return errors.Join(fmt.Errorf("unmount shell workspace: %w", err), dir.Close())
		}
		return errors.Join(dir.Close(), os.Remove(mount))
	}
	return mount, cleanup, nil
}
