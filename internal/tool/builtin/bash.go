package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/mrYush/hint/internal/sandbox"
	"github.com/mrYush/hint/internal/text"
	"github.com/mrYush/hint/internal/tool"
	"github.com/mrYush/hint/pkg/agentapi"
)

const (
	bashName = "bash"
	// defaultBashTimeout applies when the call names none.
	defaultBashTimeout = 60 * time.Second
	// maxBashTimeout caps what a call may ask for.
	maxBashTimeout = 10 * time.Minute
	// bashWaitDelay is how long, after the process exits or is killed, to
	// wait for its output pipes to close before giving up on a child that
	// inherited them.
	bashWaitDelay = 2 * time.Second
)

const bashDescription = `Run a shell command in the working directory and return its output.

` + shellDescription + `

Use it to build, test and run linters. Use runtime "sandbox" to require an offline shell with a filtered copy of the granted workspace. Regular file edits sync with a delay and deletions stay private, even in a host session. Omit runtime to follow the user's session setting. If isolation is unavailable, explain the reported reason and continue with file tools when possible. Host execution requires the user's explicit authorization. Use runtime "docker" for a Docker workload when the core has a configured VM. Prefer read_file, list_dir, glob and grep for reading and searching files. The command runs non-interactively with no stdin, in a fresh shell each call (state such as cd or exported variables does not persist). stdout and stderr are returned separately, followed by the exit code when it is not zero. The default timeout is 60 seconds; pass timeout (in seconds, up to 600) for longer builds. Output is truncated in the middle when very long.`

// errBashTimeout marks the deadline bash sets from the call's own timeout
// argument, so a deadline inherited from the caller is not reported as the
// command's timeout.
var errBashTimeout = errors.New("bash: own timeout")

type bashArgs struct {
	Command string   `json:"command" jsonschema_description:"The shell command to run"`
	Runtime string   `json:"runtime,omitempty" jsonschema_description:"Use sandbox to require native isolation, docker for an isolated Docker job, or shell (default) to follow the session setting."`
	Timeout tool.Int `json:"timeout,omitempty" jsonschema_description:"Timeout in seconds (default 60, maximum 600)"`
}

var bashSchema = tool.MustSchema(bashArgs{})

type hostMode uint8

const (
	sandboxDefault hostMode = iota
	hostSession
	hostOnce
)

type bash struct {
	root      tool.Root
	hostShell hostMode
	maxOutput int
	environ   func() []string
}

func newBash(root tool.Root, o options) agentapi.Tool {
	// No decorator timeout: the tool enforces its own per-call one, which
	// can legitimately exceed the default limit for a long build.
	return tool.WithLimits(&bash{root: root, hostShell: o.hostShell, maxOutput: o.limits.MaxOutput, environ: o.env},
		tool.Limits{Timeout: 0, MaxOutput: o.limits.MaxOutput})
}

func (*bash) Name() string                 { return bashName }
func (*bash) Description() string          { return bashDescription }
func (*bash) InputSchema() json.RawMessage { return bashSchema }
func (*bash) Class() agentapi.ActionClass  { return agentapi.ClassExecute }

// Describe implements tool.Describer. Detail is the command and nothing
// else: the permission layer derives its allow-list key from it, and a
// user confirming a command must see exactly what the shell will get.
func (*bash) Describe(_ context.Context, args json.RawMessage) (tool.Description, error) {
	var in bashArgs
	if err := tool.DecodeArgs(args, &in); err != nil {
		return tool.Description{}, err
	}
	cmd := strings.TrimSpace(in.Command)
	if cmd == "" {
		return tool.Description{}, errors.New("command is required")
	}
	summary := fmt.Sprintf("run %q", firstLineOf(cmd, 80))
	if in.Timeout > 0 {
		summary += fmt.Sprintf(" (timeout %ds)", int(in.Timeout))
	}
	return tool.Description{Summary: summary, Detail: cmd}, nil
}

// firstLineOf returns the first line of s cut at max bytes, with an
// ellipsis when anything was left out.
func firstLineOf(s string, max int) string {
	cut := false
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s, cut = s[:i], true
	}
	if len(s) > max {
		s, cut = text.Cut(s, max), true
	}
	if cut {
		s += "..."
	}
	return s
}

// Run implements agentapi.Tool.
func (t *bash) Run(ctx context.Context, callID string, args json.RawMessage) (agentapi.ToolResult, error) {
	var in bashArgs
	if err := tool.DecodeArgs(args, &in); err != nil {
		return tool.InvalidArgs(callID, bashName, err), nil
	}
	if strings.TrimSpace(in.Command) == "" {
		return tool.InvalidArgs(callID, bashName, errors.New("command is required")), nil
	}
	if in.Timeout < 0 {
		return tool.InvalidArgs(callID, bashName, errors.New("timeout must not be negative")), nil
	}
	timeout := time.Duration(min(in.Timeout, tool.Int(maxBashTimeout/time.Second))) * time.Second
	if timeout == 0 {
		timeout = defaultBashTimeout
	}

	ctx, cancel := context.WithTimeoutCause(ctx, timeout, errBashTimeout)
	defer cancel()

	switch in.Runtime {
	case "", "shell", "sandbox", "docker":
	default:
		return tool.InvalidArgs(callID, bashName, errors.New("runtime must be shell, sandbox or docker")), nil
	}

	// stdout gets the larger share: it is what the model asked for, and
	// the decorator's cap still bounds the two together.
	stdout := tool.NewBoundedBuffer(t.maxOutput * 2 / 3)
	stderr := tool.NewBoundedBuffer(t.maxOutput / 3)
	var runErr error
	exitCode := 0
	if in.Runtime == "docker" {
		exitCode, runErr = sandbox.Docker(ctx, t.root, in.Command, stdout, stderr)
	} else {
		runErr = t.runNative(ctx, in, stdout, stderr)
	}

	var b strings.Builder
	b.WriteString(stdout.String())
	if stderr.Len() > 0 {
		if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
			b.WriteByte('\n')
		}
		b.WriteString("--- stderr ---\n")
		b.WriteString(stderr.String())
	}
	text := b.String()

	note := func(s string) string {
		if text == "" {
			return s
		}
		return strings.TrimRight(text, "\n") + "\n" + s
	}

	var exit *exec.ExitError
	switch {
	case errors.Is(runErr, sandbox.ErrIncompleteSync):
		reason := ""
		if errors.Is(context.Cause(ctx), errBashTimeout) {
			reason = fmt.Sprintf("[timed out after %s] ", timeout)
		} else if ctx.Err() != nil {
			reason = "[canceled] "
		}
		return agentapi.ErrorResult(callID, bashName, note(reason+runErr.Error())), nil
	case runErr == nil && exitCode != 0:
		return agentapi.ErrorResult(callID, bashName, note(fmt.Sprintf("[exit code %d]", exitCode))), nil
	case runErr == nil:
		if text == "" {
			text = "(no output)"
		}
		return agentapi.TextResult(callID, bashName, text), nil
	case errors.Is(context.Cause(ctx), errBashTimeout):
		return agentapi.ErrorResult(callID, bashName, note(fmt.Sprintf("[timed out after %s; process killed]", timeout))), nil
	case ctx.Err() != nil:
		return agentapi.ErrorResult(callID, bashName, note("[canceled]")), nil
	case errors.Is(runErr, exec.ErrWaitDelay):
		if t.hostShell == hostOnce && runtime.GOOS != "windows" {
			return agentapi.ErrorResult(callID, bashName, note("[foreground shell exited; a background process kept the output open and may still be running]")), nil
		}
		// The command exited, but a child kept the pipes open past the grace
		// period. Windows job cleanup terminates that child before return.
		if text == "" {
			text = "(no output)"
		}
		return agentapi.TextResult(callID, bashName, note(shellWaitDelayNote)), nil
	case errors.As(runErr, &exit):
		return agentapi.ErrorResult(callID, bashName, note(fmt.Sprintf("[exit code %d]", exit.ExitCode()))), nil
	default:
		// The shell could not be started at all: that is the tool's
		// machinery, not the command, failing.
		return agentapi.ErrorResult(callID, bashName, note(runErr.Error())), nil
	}
}

func (t *bash) runNative(ctx context.Context, args bashArgs, stdout, stderr io.Writer) error {
	// Even an explicit desktop host grant cannot enable an OS shell in a mobile embedding.
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return errors.New("shell unavailable on mobile devices")
	}
	var cmd *exec.Cmd
	var cleanup func() error
	var err error
	if t.hostShell != sandboxDefault && args.Runtime != "sandbox" {
		cmd, err = shellCommand(ctx, args.Command)
		if err == nil {
			cmd.Dir = t.root.Dir()
			cmd.Env = t.environ()
		}
	} else {
		cmd, cleanup, err = sandbox.Command(ctx, t.root, args.Command)
	}
	if err != nil {
		return fmt.Errorf("command did not start: %w", err)
	}
	// Without hint's API keys: a subprocess that prints its environment
	// must not hand them to the model (WP1.7).
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = bashWaitDelay
	}

	cmd.Stdout, cmd.Stderr = stdout, stderr
	runErr := runShellCommand(cmd)
	if cleanup != nil {
		if err := cleanup(); err != nil {
			if errors.Is(err, sandbox.ErrIncompleteSync) {
				return errors.Join(runErr, err)
			}
			return fmt.Errorf("sandbox cleanup after launch (avoid retrying): %w", err)
		}
	}
	return runErr
}
