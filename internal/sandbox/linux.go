//go:build linux && !android

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"

	"github.com/mrYush/hint/internal/tool"
)

// command uses a fixed system executable; the working tree cannot select the backend.
func command(ctx context.Context, root tool.Root, script string) (*exec.Cmd, func() error, error) {
	return bubblewrap(ctx, "/usr/bin/bwrap", root, script)
}

func bubblewrap(ctx context.Context, executable string, root tool.Root, script string) (*exec.Cmd, func() error, error) {
	if _, err := exec.LookPath(executable); err != nil {
		return nil, nil, unavailable("install bubblewrap on the core host")
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return nil, nil, unavailable("unsupported seccomp architecture")
	}
	if _, err := landlockABI(); err != nil {
		return nil, nil, unavailable(err.Error())
	}
	self, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	m, err := newMirror(ctx, root)
	if err != nil {
		return nil, nil, err
	}
	args := []string{"--die-with-parent", "--new-session", "--unshare-user", "--unshare-ipc", "--unshare-pid", "--unshare-net", "--unshare-uts", "--cap-drop", "ALL", "--clearenv"}
	// Expose the distribution's runtime and compiler, excluding local state, services and homes.
	for _, p := range []string{"/etc/alternatives", "/usr/bin", "/usr/lib", "/usr/lib64", "/usr/libexec", "/usr/include", "/usr/share", "/usr/local/go", "/bin", "/lib", "/lib64"} {
		args = append(args, "--ro-bind-try", p, p)
	}
	args = append(args, "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--dir", "/tmp/home", "--ro-bind", self, "/hint-stage", "--bind", m.job.root.Dir(), "/workspace", "--chdir", "/workspace", "--setenv", "PATH", "/usr/local/go/bin:/usr/bin:/bin", "--setenv", "HOME", "/tmp/home", "--setenv", "TMPDIR", "/tmp", "--setenv", "LANG", "C", "--remount-ro", "/", "--")
	shell := "/bin/bash"
	if _, err := os.Stat(shell); errors.Is(err, os.ErrNotExist) {
		shell = "/bin/sh"
	}
	args = append(args, "/hint-stage", "--hint-linux-stage", shell, script)
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd, m.watch(cancel), nil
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
	abi, err := landlockABI()
	if err != nil {
		return "Shell sandbox unavailable: " + err.Error() + ". " + docker
	}
	return fmt.Sprintf("Linux bubblewrap and Landlock ABI %d detected. Namespaces and seccomp checked at launch. %s %s", abi, workspaceStatus, docker)
}
