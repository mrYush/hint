// Command hint is the CLI of the agent: an interactive session by default,
// a one-shot answer with -p, and two small subcommands that look at the
// configuration (models) and the recorded conversations (sessions).
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/mrYush/hint/internal/config"
	"github.com/mrYush/hint/internal/permission"
	"github.com/mrYush/hint/internal/shell"
)

// Build metadata. A release build sets these through -ldflags "-X main.version=..."
// (see .goreleaser.yaml); a plain go build reports a development binary.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// buildVersion is what hint --version prints after the command name.
func buildVersion() string {
	info, _ := debug.ReadBuildInfo()
	return formatVersion(version, commit, date, info)
}

// formatVersion combines the -ldflags values with what the Go toolchain
// stamps into the binary on its own: the module version of a
// `go install ...@v0.2.0`, and the commit and its time of a `go build`
// inside a checkout. The flags win when set, so a release build is
// described the same way whichever path produced it.
func formatVersion(version, commit, date string, info *debug.BuildInfo) string {
	if info == nil {
		return fmt.Sprintf("%s (commit %s, built %s)", version, commit, date)
	}
	if version == "dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
		version = info.Main.Version
	}
	stamped, modified := false, false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			if commit == "none" && s.Value != "" {
				commit, stamped = s.Value, true
				if len(commit) > 7 {
					commit = commit[:7]
				}
			}
		case "vcs.time":
			if date == "unknown" && s.Value != "" {
				date = s.Value
			}
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	// A dirty tree only means something for a commit the toolchain found
	// itself; a release build names its commit and is built clean.
	if stamped && modified {
		commit += "-dirty"
	}
	return fmt.Sprintf("%s (commit %s, built %s)", version, commit, date)
}

func main() {
	env, _ := processEnvironment()
	root := newRootCommandWithEnvironment(env)
	if err := root.Execute(); err != nil {
		code := 1
		if errors.Is(err, errFlagUsage) {
			code = 2
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, shell.ErrInterrupted) {
			code = 130
		}
		var interrupted *signalError
		if errors.As(err, &interrupted) {
			code = interrupted.code
		}
		if code != 130 && code != 143 {
			fmt.Fprintln(os.Stderr, "hint:", err)
		}
		os.Exit(code)
	}
}

var errFlagUsage = errors.New("invalid command-line flags")

// outputFormat is how a one-shot answer is printed.
type outputFormat string

const (
	// outputText streams the answer as it arrives. The default.
	outputText outputFormat = "text"
	// outputJSON prints one JSON object after the turn, for scripts.
	outputJSON outputFormat = "json"
)

// options are the choices of one invocation, as read from the flags.
type options struct {
	env           environment
	flags         config.Flags
	mode          permission.Mode
	session       sessionMode
	sessionID     string
	debug         bool
	output        outputFormat
	indexMaxBytes int64
	// connect names a running `hint serve` to use instead of an
	// in-process core: connectAuto, unix:/path or tcp:host:port. Empty
	// runs the core in this process.
	connect string
	// maxTurns overrides the built-in iteration cap when non-nil.
	// A negative value means no cap.
	maxTurns *int
	// tui runs the interactive session as the full-screen shell; false is
	// the line REPL (--plain, or no terminal on stdout).
	tui bool
}

// newRootCommand builds the command tree. Flags are bound to locals and
// folded into an options value inside RunE, so that the code doing the
// work never sees cobra.
func newRootCommand() *cobra.Command {
	env, _ := processEnvironment()
	return newRootCommandWithEnvironment(env)
}

func newRootCommandWithEnvironment(env environment) *cobra.Command {
	var flags config.Flags
	var ask, autoEdit, yolo bool
	var trustProfile string
	var continueLast, resume, noSession bool
	var sessionID, prompt, output, rpcMode, connect string
	var debug, tuiMode, plain bool
	var indexMaxBytes int64
	var contextWindow, instructionBudget, overviewDepth, overviewEntries, maxTurns int
	var summarizeInstructions bool

	rootCmd := &cobra.Command{
		Use:           "hint [flags] [-p \"question\"]",
		Version:       buildVersion(),
		Short:         "A developer assistant that reads, edits and runs your project",
		SilenceErrors: true,
		SilenceUsage:  true,
		Long: `hint is an agent for the directory you run it in. Without arguments it
starts an interactive session: type a question, read the answer, ask the
next one; the conversation is recorded and can be continued later with
-c. With -p it answers one question and exits, which is what a script
wants; --output json makes the answer machine-readable.

A question given as plain arguments (hint "question") still works as a
one-shot for compatibility and prints a note about -p.

The interactive session is a full-screen shell on a terminal; --plain
keeps the line REPL.`,
		Example: `  hint                                   # interactive session (full-screen shell)
  hint --plain                           # the same as a line REPL
  hint -p "what does main.go do?"        # one answer, then exit
  hint -p "list the tests" --output json # for scripts
  hint --yolo --max-turns 0 -p "fix the tests" # unattended, no turn cap
  hint -c                                # continue this directory's last session
  hint --session 3f2a                    # continue the session whose id starts with 3f2a
  hint sessions                          # list this directory's sessions
  hint models                            # list the models the profile serves
  hint mcp status                        # connect to the configured MCP servers
  hint serve                             # JSON-RPC on a local socket
  hint --connect -c                      # join that server from another terminal
  hint --mode rpc                        # the same protocol on stdin/stdout`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// main prints each error once and selects its exit status.
			if indexMaxBytes < 512<<10 {
				return fmt.Errorf("%w: --index-max-bytes must be at least 524288 bytes", errFlagUsage)
			}
			turns, err := turnLimit(cmd)
			if err != nil {
				return err
			}
			mode := runMode(ask, autoEdit, yolo)
			if trustProfile != "" {
				var err error
				mode, err = permission.ParseMode(trustProfile)
				if err != nil {
					return fmt.Errorf("%w: --trust-profile: %w", errFlagUsage, err)
				}
			}
			if connect != "" && trustProfile != "" {
				return fmt.Errorf("%w: --trust-profile cannot change a running server; choose it when starting hint serve", errFlagUsage)
			}
			opts := options{
				indexMaxBytes: indexMaxBytes,
				env:           env,
				flags:         flags,
				mode:          mode,
				session:       sessionModeOf(continueLast, resume, noSession, sessionID),
				sessionID:     sessionID,
				debug:         debug,
				connect:       connect,
				tui:           useTUI(tuiMode, plain, os.Stdout),
				maxTurns:      turns,
			}
			if rpcMode != "" && rpcMode != "rpc" {
				return fmt.Errorf("%w: --mode must be rpc, not %q", errFlagUsage, rpcMode)
			}
			if rpcMode == "rpc" {
				ctx, stop := signalContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
				defer stop()
				return cancellationError(ctx, serveStdio(ctx, opts))
			}
			switch outputFormat(output) {
			case outputText, outputJSON:
				opts.output = outputFormat(output)
			default:
				return fmt.Errorf("%w: --output must be text or json, not %q", errFlagUsage, output)
			}
			inv, err := dispatch(prompt, args, opts.output, os.Stdin)
			if err != nil {
				return err
			}
			if tuiMode && !inv.interactive {
				return fmt.Errorf("%w: --tui requires an interactive session", errFlagUsage)
			}
			if inv.note != "" {
				fmt.Fprintln(os.Stderr, "hint:", inv.note)
			}
			// SIGTERM always ends the run. Ctrl-C ends a one-shot too,
			// which the provider layer reports as a cancel — never as a
			// network failure that would trigger a fake failover; the
			// REPL handles Ctrl-C itself, cancelling the turn and keeping
			// the session.
			signals := []os.Signal{syscall.SIGTERM}
			if !inv.interactive {
				signals = append(signals, os.Interrupt)
			}
			ctx, stop := signalContext(cmd.Context(), signals...)
			defer stop()
			return cancellationError(ctx, run(ctx, opts, inv, stdio{in: os.Stdin, out: os.Stdout, err: os.Stderr, tty: isTerminal(os.Stdin)}))
		},
	}

	rootCmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return fmt.Errorf("%w: %w", errFlagUsage, err) })

	rootCmd.Flags().StringVarP(&prompt, "prompt", "p", "", "Answer this one question and exit instead of starting a session")
	rootCmd.Flags().StringVar(&output, "output", string(outputText), "Output of a one-shot answer: text or json")
	rootCmd.Flags().StringVar(&rpcMode, "mode", "", "Speak JSON-RPC on stdin/stdout instead of running the CLI (rpc)")
	// The CLI is a client of the core either way; --connect only changes
	// which process runs it. A bare --connect finds the server through
	// the files hint serve wrote; a value names the address outright.
	rootCmd.Flags().StringVar(&connect, "connect", "", "Use a running hint serve instead of an in-process core: bare, unix:/path or tcp:localhost:port")
	rootCmd.Flags().Lookup("connect").NoOptDefVal = connectAuto
	// The full-screen shell is the interactive session on a terminal;
	// --plain keeps the line REPL (a terminal that cannot draw it, a
	// transcript to copy from). --tui was the opt-in while the shell was
	// new and stays as a no-op so that scripts and habits keep working.
	rootCmd.Flags().BoolVar(&plain, "plain", false, "Run the interactive session as a line REPL instead of the full-screen TUI")
	rootCmd.Flags().BoolVar(&tuiMode, "tui", false, "Run the interactive session as the full-screen TUI (the default on a terminal)")
	_ = rootCmd.Flags().MarkHidden("tui")
	rootCmd.MarkFlagsMutuallyExclusive("connect", "mode")
	rootCmd.MarkFlagsMutuallyExclusive("plain", "tui")

	// Run modes are a policy of this run, not part of a provider profile,
	// so they are plain flags rather than config.Flags. --ask exists so
	// that a script can spell the default out; the three are exclusive
	// and cobra rejects two at once.
	rootCmd.Flags().BoolVar(&ask, "ask", false, "Confirm every file edit and shell command (the default)")
	rootCmd.Flags().BoolVar(&autoEdit, "auto-edit", false, "Apply file edits without asking; still confirm shell commands")
	rootCmd.Flags().BoolVar(&yolo, "yolo", false, "Run every edit and command without asking (dangerous)")
	rootCmd.Flags().StringVar(&trustProfile, "trust-profile", "", "Permission profile: strict, read or edit (develop and trusted require sandbox support)")
	rootCmd.MarkFlagsMutuallyExclusive("ask", "auto-edit", "yolo", "trust-profile")

	// Session selection. A run records its conversation by default; -c,
	// -r and --session pick an earlier one of this directory instead.
	rootCmd.Flags().BoolVarP(&continueLast, "continue", "c", false, "Continue the most recent session of this directory")
	rootCmd.Flags().BoolVarP(&resume, "resume", "r", false, "Pick a session of this directory to continue")
	rootCmd.Flags().StringVar(&sessionID, "session", "", "Continue the session of this directory with this id (a unique prefix will do)")
	rootCmd.Flags().BoolVar(&noSession, "no-session", false, "Do not record this conversation")
	rootCmd.MarkFlagsMutuallyExclusive("continue", "resume", "session", "no-session")

	// String configuration flags default to empty; numeric and boolean
	// overrides are passed only when Changed. Built-in defaults live in
	// internal/config, so an omitted flag cannot override the files.
	pf := rootCmd.PersistentFlags()
	pf.Int64Var(&indexMaxBytes, "index-max-bytes", 128<<20, "Maximum local code-index storage allowance in bytes, including rollback-journal headroom")
	pf.StringVar(&flags.Autonomy, "autonomy", "", "Task decisions: interactive or delegated (does not change permissions)")
	pf.StringVar(&flags.Provider, "provider", "", "Provider profile to use for this run")
	pf.StringVar(&flags.APIURL, "api-url", "", "Base URL of the provider API (overrides the selected profile)")
	pf.StringVar(&flags.APIKey, "api-key", "", "API key (overrides the selected profile)")
	pf.StringVar(&flags.Model, "model", "", "Model name (overrides the selected profile)")
	pf.IntVar(&contextWindow, "context-window", 0, "Context window of the model in tokens (overrides the selected profile)")
	pf.IntVar(&instructionBudget, "instruction-budget", 0, "Bytes all HINT.md-style instruction files may take together (default 32768)")
	pf.IntVar(&overviewDepth, "overview-depth", 0, "Directory levels listed in the system prompt; 0 for none (default 2)")
	pf.IntVar(&overviewEntries, "overview-entries", 0, "Cap on the entries listed in the system prompt (default 100)")
	// A bare --summarize-instructions means true; =false still turns a
	// config file's setting off for one run.
	pf.BoolVar(&summarizeInstructions, "summarize-instructions", false, "Let the model summarize instruction files that do not fit the budget even as outlines (default false)")
	pf.StringVar(&flags.Completion, "completion", "", "When the TUI asks a model to continue what you type: off, tab, idle or both (default off)")
	pf.BoolVar(&debug, "debug", false, "Write the run's requests, responses and tool calls (keys masked) to a log file")
	pf.IntVar(&maxTurns, "max-turns", 25, "Maximum tool-calling rounds in one turn; 0 removes the cap")

	// Cobra parses typed values; Changed preserves explicit 0 and false.
	// The persistent hook also applies to subcommands sharing config.Flags.
	// Flag-group failures are usage errors, so they exit 2.
	rootCmd.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if err := cmd.ValidateFlagGroups(); err != nil {
			return fmt.Errorf("%w: %w", errFlagUsage, err)
		}
		if pf.Changed("autonomy") {
			if connect != "" {
				return fmt.Errorf("%w: --autonomy is set on hint serve, not on a connected client", errFlagUsage)
			}
			key, _, err := config.LookupKey("autonomy")
			if err != nil {
				return err
			}
			flags.Autonomy, err = key.Normalize(flags.Autonomy)
			if err != nil {
				return fmt.Errorf("%w: --%w", errFlagUsage, err)
			}
		}
		if pf.Changed("context-window") {
			flags.ContextWindow = &contextWindow
		}
		if pf.Changed("instruction-budget") {
			flags.InstructionBudget = &instructionBudget
		}
		if pf.Changed("overview-depth") {
			flags.OverviewDepth = &overviewDepth
		}
		if pf.Changed("overview-entries") {
			flags.OverviewEntries = &overviewEntries
		}
		if pf.Changed("summarize-instructions") {
			flags.SummarizeInstructions = &summarizeInstructions
		}
		return nil
	}

	rootCmd.AddCommand(newSessionsCommand(env), newModelsCommand(&flags, env), newServeCommand(&flags, &indexMaxBytes, env), newSetupCommand(&flags, env), newConfigCommand(&flags, env), newMCPCommand(&flags), extractionCommand())
	wrapUsageValidation(rootCmd)
	return rootCmd
}

// invocation is which of the run modes the flags and arguments asked for.
type invocation struct {
	// interactive is the REPL; otherwise question is answered once.
	interactive bool
	question    string
	// note is printed on stderr before the run: today, the migration
	// hint for a positional question.
	note string
}

// dispatch picks the run mode: -p is a one-shot, plain arguments are the
// compatibility one-shot with a note, and nothing at all is the
// interactive session — which needs a terminal to read from.
func dispatch(prompt string, args []string, output outputFormat, stdin *os.File) (invocation, error) {
	positional := strings.TrimSpace(strings.Join(args, " "))
	switch {
	case prompt != "" && positional != "":
		return invocation{}, fmt.Errorf("%w: give the question either with -p or as arguments, not both", errFlagUsage)
	case prompt != "":
		return invocation{question: prompt}, nil
	case positional != "":
		return invocation{
			question: positional,
			note:     fmt.Sprintf("a question as arguments is deprecated; use: hint -p %q (bare hint starts an interactive session)", positional),
		}, nil
	}
	if output != outputText {
		return invocation{}, fmt.Errorf("--output %s needs a one-shot question: hint -p \"question\" --output %s", output, output)
	}
	if !isTerminal(stdin) {
		return invocation{}, errors.New("stdin is not a terminal, so there is nobody to ask; use hint -p \"question\" for a non-interactive run")
	}
	return invocation{interactive: true}, nil
}

// useTUI decides the shape of the interactive session: the full-screen
// shell when stdout is a terminal to draw on, unless --plain asks for the
// line REPL; --tui asks for the shell outright. A one-shot ignores it.
func useTUI(tuiFlag, plain bool, stdout *os.File) bool {
	switch {
	case plain:
		return false
	case tuiFlag:
		return true
	default:
		return isTerminal(stdout)
	}
}

// isTerminal reports whether f is a character device — a tty, but also
// /dev/null; a pipe or a regular file is not.
func isTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// turnLimit reads --max-turns. A nil result keeps the built-in cap of 25.
// Zero removes the cap, which the agent loop stores as a negative limit.
// A negative flag value is a usage error.
func turnLimit(cmd *cobra.Command) (*int, error) {
	if !cmd.Flags().Changed("max-turns") {
		return nil, nil
	}
	n, err := cmd.Flags().GetInt("max-turns")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errFlagUsage, err)
	}
	if n < 0 {
		return nil, fmt.Errorf("%w: --max-turns must be zero or positive, not %d", errFlagUsage, n)
	}
	if n == 0 {
		unlimited := -1
		return &unlimited, nil
	}
	return &n, nil
}

// runMode maps the three exclusive flags onto a [permission.Mode]; none
// set is ask.
func runMode(ask, autoEdit, yolo bool) permission.Mode {
	switch {
	case yolo:
		return permission.ModeYolo
	case autoEdit:
		return permission.ModeAutoEdit
	case ask:
		return permission.ModeAsk
	default:
		return permission.ModeAsk
	}
}

// sessionMode says which session a run records into.
type sessionMode int

const (
	// sessionNew starts a fresh session. The default.
	sessionNew sessionMode = iota
	// sessionContinue appends to the directory's most recent session.
	sessionContinue
	// sessionResume lets the user pick one of the directory's sessions.
	sessionResume
	// sessionByID continues the session named by --session.
	sessionByID
	// sessionOff records nothing.
	sessionOff
)

// sessionModeOf maps the exclusive session flags onto a sessionMode.
func sessionModeOf(continueLast, resume, noSession bool, id string) sessionMode {
	switch {
	case noSession:
		return sessionOff
	case id != "":
		return sessionByID
	case resume:
		return sessionResume
	case continueLast:
		return sessionContinue
	default:
		return sessionNew
	}
}

func cancellationError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

func wrapUsageValidation(cmd *cobra.Command) {
	if validate := cmd.Args; validate != nil {
		cmd.Args = func(cmd *cobra.Command, args []string) error {
			if err := validate(cmd, args); err != nil {
				return fmt.Errorf("%w: %w", errFlagUsage, err)
			}
			return nil
		}
	}
	for _, child := range cmd.Commands() {
		wrapUsageValidation(child)
	}
}
