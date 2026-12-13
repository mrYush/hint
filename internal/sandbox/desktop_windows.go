package sandbox

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/mrYush/hint/internal/tool"
	"golang.org/x/sys/windows"
)

func windowsBackend() (string, error) {
	v := windows.RtlGetVersion()
	if v.BuildNumber < 26100 {
		return "", unavailable("MXC requires an updated Windows 11 installation")
	}
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", unavailable("cannot locate Program Files")
	}
	dir := filepath.Join(base, "Hint", "sandbox", "private-job-v1")
	for _, name := range []string{"node.exe", "mxc.mjs", "mxc-policy.mjs", "node_modules/@microsoft/mxc-sdk/package.json"} {
		if i, e := os.Stat(filepath.Join(dir, name)); e != nil || !i.Mode().IsRegular() {
			return "", unavailable("install the Hint MXC package for Windows 11")
		}
	}
	return dir, nil
}

// Status reports prerequisites only. The SDK checks native containment at launch.
func Status() string {
	if _, err := windowsBackend(); err != nil {
		return "Shell " + err.Error() + ". Docker VM unavailable."
	}
	return "Windows MXC installed. ProcessContainer checked at launch. " + workspaceStatus + " Microsoft may receive MXC diagnostics. Docker VM unavailable."
}

func command(ctx context.Context, root tool.Root, script string) (*exec.Cmd, func() error, error) {
	dir, err := windowsBackend()
	if err != nil {
		return nil, nil, err
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, nil, err
	}
	m, err := newMirror(ctx, root)
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "node.exe"), filepath.Join(dir, "mxc.mjs"), "--private-job", m.jobDir, script)
	cmd.Dir = dir
	cmd.Env = []string{"SystemRoot=" + filepath.Dir(system), "PATH=" + system, "TEMP=" + m.scratch, "TMP=" + m.scratch}
	return cmd, m.watch(cancel), nil
}
