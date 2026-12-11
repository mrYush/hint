package sandbox

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

const helperDir = "/usr/local/libexec/hint-sandbox"
const python = helperDir + "/venv/bin/python3"

//go:embed supervisor_darwin.py
var supervisor string

func desktopDependencies() (string, error) {
	if _, err := os.Stat("/usr/local/lib/libfuse.2.dylib"); err != nil {
		return "", fmt.Errorf("install macFUSE 5 and approve its kernel extension")
	}
	mount := helperDir + "/hint-shell-mount"
	for _, path := range []string{mount, python} {
		if _, err := exec.LookPath(path); err != nil {
			return "", fmt.Errorf("install the desktop sandbox helper at %s", path)
		}
	}
	return mount, nil
}
func desktopSystemRoots(_ string) []string {
	home, _ := os.UserHomeDir()
	return []string{"/System", "/Library", "/Applications", "/usr", "/bin", "/sbin", "/private/etc", "/private/var/db", "/opt/homebrew", filepath.Join(home, "Library")}
}
func prepareDesktop(helper string) (desktopJob, error) {
	// The private parent controls access even when the mounted root has public mode bits.
	parent, err := os.MkdirTemp("", "hint-shell-")
	if err != nil {
		return desktopJob{}, err
	}
	mount := filepath.Join(parent, "workspace")
	if err = os.Mkdir(mount, 0700); err != nil {
		return desktopJob{}, errors.Join(err, os.Remove(parent))
	}
	cleanup := func() error {
		err := os.Remove(mount)
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		return errors.Join(err, os.Remove(parent))
	}
	real, err := filepath.EvalSymlinks(mount)
	if err != nil {
		return desktopJob{}, errors.Join(err, cleanup())
	}
	env := []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
	// The default kernel backend honors novncache; FSKit retains missing names after host writes.
	j := desktopJob{helper: helper, mount: real, env: env,
		opts:    []string{"-o", "nosuid,nodev,nobrowse,use_ino,novncache,attr_timeout=0,entry_timeout=0,negative_timeout=0"},
		cleanup: cleanup}
	j.shell = func(ctx context.Context, script string) (*exec.Cmd, func() error, error) {
		read, write, err := os.Pipe()
		if err != nil {
			return nil, nil, err
		}
		closeWriter := sync.OnceValue(write.Close)
		cmd := exec.CommandContext(ctx, python, "-I", "-c", supervisor, real, script)
		cmd.Dir = helperDir
		cmd.Env = env
		cmd.Stdin = read
		cmd.Cancel = closeWriter
		cmd.WaitDelay = 15 * time.Second
		return cmd, func() error { return errors.Join(closeWriter(), read.Close()) }, nil
	}
	return j, nil
}
