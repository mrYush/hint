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
	"time"

	"github.com/mrYush/hint/internal/tool"
)

// command uses a fixed system executable; the working tree cannot select the backend.
func command(ctx context.Context, root tool.Root, script string) (*exec.Cmd, func() error, error) {
	return bubblewrap(ctx, "/usr/bin/bwrap", root, script)
}

func bubblewrap(ctx context.Context, executable string, root tool.Root, script string) (*exec.Cmd, func() error, error) {
	args, _, err := probeLinux(ctx, executable)
	if err != nil {
		return nil, nil, err
	}
	m, err := newMirror(ctx, root)
	if err != nil {
		return nil, nil, err
	}
	args = append(args, "--bind", m.job.root.Dir(), "/workspace")
	args = append(args, runtimeArgs()...)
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

// Exercise kernel and distribution policy without exposing a project or running a shell.
// Reuse the exact namespace and mount setup when the real job starts.
func probeLinux(ctx context.Context, executable string) ([]string, uintptr, error) {
	if _, err := exec.LookPath(executable); err != nil {
		return nil, 0, unavailable("install bubblewrap on the core host")
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return nil, 0, unavailable("unsupported seccomp architecture")
	}
	abi, err := landlockABI()
	if err != nil {
		return nil, 0, unavailable(err.Error())
	}
	self, err := os.Executable()
	if err != nil {
		return nil, 0, err
	}
	args := namespaceArgs(self)
	probe := append(args, "--dir", "/workspace")
	probe = append(probe, runtimeArgs()...)
	probe = append(probe, "/hint-stage", "--hint-linux-probe")
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, probe...)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.WaitDelay = time.Second
	output, err := cmd.Output()
	if err != nil || string(output) != "policy-ready" {
		if ctx.Err() != nil {
			return nil, 0, unavailable("Linux policy check canceled or timed out")
		}
		return nil, 0, unavailable("bubblewrap policy check failed; check user namespaces, seccomp and the distribution's bwrap AppArmor profile")
	}
	return args, abi, nil
}

func namespaceArgs(self string) []string {
	args := []string{"--die-with-parent", "--new-session", "--unshare-user", "--unshare-ipc", "--unshare-pid", "--unshare-net", "--unshare-uts", "--cap-drop", "ALL", "--clearenv"}
	// Expose the distribution's runtime and compiler, excluding local state, services and homes.
	for _, p := range []string{"/etc/alternatives", "/usr/bin", "/usr/lib", "/usr/lib64", "/usr/libexec", "/usr/include", "/usr/share", "/usr/local/go", "/bin", "/lib", "/lib64"} {
		args = append(args, "--ro-bind-try", p, p)
	}
	args = append(args, "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--dir", "/tmp/home", "--ro-bind", self, "/hint-stage")
	return args
}

func runtimeArgs() []string {
	return []string{"--chdir", "/workspace", "--setenv", "PATH", "/usr/local/go/bin:/usr/bin:/bin", "--setenv", "HOME", "/tmp/home", "--setenv", "TMPDIR", "/tmp", "--setenv", "LANG", "C", "--remount-ro", "/", "--"}
}

// Status describes runtime dependencies without mounting a workspace.
func Status() string {
	docker := "Docker VM configured; checked at launch."
	if err := dockerDependencies(); err != nil {
		docker = "Docker VM: " + err.Error()
	}
	_, abi, err := probeLinux(context.Background(), "/usr/bin/bwrap")
	if err != nil {
		return "Shell " + err.Error() + ". " + docker
	}
	return fmt.Sprintf("Linux bubblewrap, seccomp and Landlock ABI %d passed the policy check. %s %s", abi, workspaceStatus, docker)
}
