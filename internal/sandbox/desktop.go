//go:build darwin || windows

package sandbox

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/rpc"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mrYush/hint/internal/sandbox/workspacefs"
	"github.com/mrYush/hint/internal/tool"
)

type desktopJob struct {
	helper, mount string
	opts, env     []string
	mountStderr   io.Writer
	shell         func(context.Context, string) (*exec.Cmd, func() error, error)
	cleanup       func() error
}

type mountLifetime chan struct{}

// Wait notifies the helper to unmount while its filesystem RPC connection is still usable.
func (m mountLifetime) Wait(_ bool, _ *bool) error { <-m; return nil }

type pipeConn struct {
	io.Reader
	io.WriteCloser
}

func command(ctx context.Context, root tool.Root, script string) (*exec.Cmd, func() error, error) {
	helper, err := desktopDependencies()
	if err != nil {
		return nil, nil, unavailable(err.Error())
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, err
	}
	if !desktopProjectAllowed(root.Dir(), home) {
		return nil, nil, unavailable("select a project outside home, system and credential-store roots")
	}
	jobCtx, cancel := context.WithCancel(ctx)
	viewCtx, stopView := context.WithCancel(context.WithoutCancel(ctx))
	finishContexts := func() { cancel(); stopView() }
	view, err := workspacefs.New(viewCtx, root)
	if err != nil {
		finishContexts()
		return nil, nil, unavailable(err.Error())
	}
	job, err := prepareDesktop(helper)
	if err != nil {
		finishContexts()
		return nil, nil, errors.Join(unavailable(err.Error()), view.Close())
	}
	stop, err := startMount(jobCtx, cancel, stopView, view, job)
	if err != nil {
		finishContexts()
		return nil, nil, errors.Join(unavailable(err.Error()), view.Close(), job.cleanup())
	}
	cmd, finish, err := job.shell(jobCtx, script)
	release := func() error {
		err := stop()
		finishContexts()
		return errors.Join(err, view.Close(), job.cleanup())
	}
	if err != nil {
		return nil, nil, errors.Join(unavailable(err.Error()), release())
	}
	return cmd, func() error { return errors.Join(finish(), release()) }, nil
}

func desktopProjectAllowed(project, home string) bool {
	inside := func(parent, child string) bool {
		rel, err := filepath.Rel(parent, child)
		return err == nil && filepath.IsLocal(rel)
	}
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil || inside(project, tmp) || inside(project, home) || filepath.Dir(project) == project {
		return false
	}
	if inside(home, project) {
		rel, _ := filepath.Rel(home, project)
		for _, name := range strings.Split(rel, string(filepath.Separator)) {
			if strings.HasPrefix(name, ".") {
				return false
			}
		}
	}
	for _, system := range desktopSystemRoots(project) {
		if system != "" && (inside(project, system) || inside(system, project)) {
			return false
		}
	}
	return true
}

func startMount(ctx context.Context, cancel, stopView context.CancelFunc, v *workspacefs.View, j desktopJob) (func() error, error) {
	probe := ".hint-mount-" + rand.Text()
	server := rpc.NewServer()
	lifetime := make(mountLifetime)
	if err := server.RegisterName("Lifetime", lifetime); err != nil {
		return nil, err
	}
	if err := server.RegisterName("Workspace", v); err != nil {
		return nil, err
	}
	cmd := exec.Command(j.helper, append([]string{"mount", j.mount, probe}, j.opts...)...)
	cmd.Env = j.env
	cmd.Dir = filepath.Dir(j.helper)
	// A failed mount launcher can leave a descendant holding the stderr pipe open.
	cmd.WaitDelay = time.Second
	diagnostics := tool.NewBoundedBuffer(2048)
	cmd.Stderr = diagnostics
	if j.mountStderr != nil {
		cmd.Stderr = io.MultiWriter(diagnostics, j.mountStderr)
	}
	// Use explicit pipes so Wait cannot close the RPC reader during the last callback.
	fromChild, childOutput, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	childInput, toChild, err := os.Pipe()
	if err != nil {
		return nil, errors.Join(err, fromChild.Close(), childOutput.Close())
	}
	cmd.Stdin, cmd.Stdout = childInput, childOutput
	err = cmd.Start()
	err = errors.Join(err, childInput.Close(), childOutput.Close())
	if err != nil {
		if cmd.Process != nil {
			err = errors.Join(err, cmd.Process.Kill(), cmd.Wait())
		}
		return nil, errors.Join(err, fromChild.Close(), toChild.Close())
	}
	done := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(done)
		cancel()
	}()
	served := make(chan struct{})
	go func() { server.ServeConn(pipeConn{Reader: fromChild, WriteCloser: toChild}); close(served) }()
	stop := func() error {
		close(lifetime)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			stopView()
			_ = toChild.Close()
			_ = cmd.Process.Kill()
			<-done
		}
		readErr := fromChild.Close()
		<-served
		if waitErr != nil {
			return errors.Join(fmt.Errorf("workspace helper: %w (%s)", waitErr, diagnostics.String()), readErr)
		}
		return readErr
	}
	// FUSE Init can precede kernel attachment. Only this mount serves the random probe.
	startup, stopStartup := context.WithTimeout(ctx, 20*time.Second)
	defer stopStartup()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return nil, errors.Join(errors.New("workspace helper exited before mount"), stop())
		case <-startup.Done():
			return nil, errors.Join(fmt.Errorf("mount did not become ready: %w", startup.Err()), stop())
		case <-tick.C:
			if _, err := os.Stat(filepath.Join(j.mount+string(filepath.Separator), probe)); err == nil {
				return stop, nil
			}
		}
	}
}

// Status checks the optional installed executables without mounting a workspace.
func Status() string {
	if _, err := desktopDependencies(); err != nil {
		return "Shell sandbox unavailable: " + err.Error() + ". Docker VM requires Linux x86-64."
	}
	return "Desktop shell helpers installed. Offline isolation and workspace mounting are checked at launch. Docker VM requires Linux x86-64."
}
