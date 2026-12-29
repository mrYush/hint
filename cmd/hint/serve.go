package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/mrYush/hint/internal/config"
	"github.com/mrYush/hint/internal/permission"
	"github.com/mrYush/hint/internal/rpc"
)

func newServeCommand(flags *config.Flags, indexMaxBytes *int64, env environment) *cobra.Command {
	var listen, trustProfile string
	var ask, autoEdit, yolo, debug bool
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve the agent on a local socket for other clients",
		Long: `hint serve listens for JSON-RPC clients. On macOS and Linux the
default is a Unix socket; on Windows it is a loopback TCP port. The
auth token is written next to the socket, mode 0600, and every client
must present it in hello.

Permissions are answered by the client that started the turn, not on
this process's stdin. Another terminal joins with hint --connect.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			if *indexMaxBytes < 512<<10 {
				return fmt.Errorf("%w: --index-max-bytes must be at least 524288 bytes", errFlagUsage)
			}
			if err := env.validate(); err != nil {
				return err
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
			opts := options{
				env:           env,
				indexMaxBytes: *indexMaxBytes,
				flags:         *flags,
				mode:          mode,
				debug:         debug,
				maxTurns:      turns,
			}
			ctx, stop := signalContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return cancellationError(ctx, serveListen(ctx, opts, listen))
		},
	}
	cmd.Flags().StringVar(&listen, "listen", "", "Address to listen on, as unix:/path or tcp:localhost:port (loopback only)")
	cmd.Flags().BoolVar(&ask, "ask", false, "Confirm every file edit and shell command (the default)")
	cmd.Flags().BoolVar(&autoEdit, "auto-edit", false, "Apply file edits without asking; still confirm shell commands")
	cmd.Flags().BoolVar(&yolo, "yolo", false, "Run every edit and command without asking (dangerous)")
	cmd.Flags().BoolVar(&debug, "debug", false, "Write the run's requests, responses and tool calls (keys masked) to a log file")
	cmd.Flags().StringVar(&trustProfile, "trust-profile", "", "Permission profile: strict, read or edit")
	cmd.MarkFlagsMutuallyExclusive("ask", "auto-edit", "yolo", "trust-profile")
	return cmd
}

// serveStdio is `hint --mode rpc`: the same server, on the process pipes,
// with no token. The parent that holds the pipes is the credential.
func serveStdio(ctx context.Context, opts options) error {
	eng, cleanup, err := newRPCEngine(ctx, opts, os.Stderr)
	if err != nil {
		return err
	}
	defer cleanup()
	warnYolo(opts.mode)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	fmt.Fprintln(os.Stderr, "hint: rpc on stdio")
	srv := &rpc.Server{Engine: eng, Version: buildVersion(), Stop: cancel}
	defer srv.Close()
	// An inherited stdin can block even when closed from another goroutine.
	// The pipe lets cancellation release the decoder before engine cleanup.
	input, writer := io.Pipe()
	defer func() { _ = input.Close() }()
	go func() {
		_, err := io.Copy(writer, os.Stdin)
		_ = writer.CloseWithError(err)
	}()
	stopRead := context.AfterFunc(ctx, func() { _ = input.CloseWithError(ctx.Err()) })
	defer stopRead()
	return srv.ServeStdio(ctx, input, os.Stdout)
}

func serveListen(ctx context.Context, opts options, listen string) error {
	eng, cleanup, err := newRPCEngine(ctx, opts, os.Stderr)
	if err != nil {
		return err
	}
	defer cleanup()
	warnYolo(opts.mode)

	if opts.env.home == "" {
		return fmt.Errorf("home directory is unavailable")
	}
	lis, token, err := publish(rpc.RuntimeDir(opts.env.home, opts.env.lookup), listen, os.Stderr)
	if err != nil {
		return err
	}
	defer func() { _ = lis.Close() }()
	if lis.Addr().Network() == "unix" {
		defer func() { _ = os.Remove(lis.Addr().String()) }()
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	srv := &rpc.Server{Engine: eng, Token: token, Version: buildVersion(), Stop: cancel}
	return srv.Serve(ctx, lis)
}

// publish opens the listener a `hint serve` answers on and leaves under
// dir what a `hint --connect` needs to find it: a fresh auth.token and
// the endpoint. Both are written only once the address is ours: a serve
// that fails because another one is running must not replace the files
// that one's clients read. listen is the user's address or "" for the
// platform default under dir. The caller closes the listener and removes
// a Unix socket.
func publish(dir, listen string, stderr io.Writer) (net.Listener, string, error) {
	network, addr, err := parseListen(listen, dir)
	if err != nil {
		return nil, "", err
	}
	lis, err := rpc.Listen(network, addr)
	if err != nil {
		return nil, "", err
	}
	token, err := rpc.WriteToken(dir)
	if err == nil {
		err = rpc.WriteEndpoint(dir, lis.Addr().Network(), lis.Addr().String())
	}
	if err != nil {
		_ = lis.Close()
		return nil, "", err
	}
	fmt.Fprintf(stderr, "hint: listening on %s %s\n", lis.Addr().Network(), lis.Addr().String())
	fmt.Fprintf(stderr, "hint: auth token: %s\n", filepath.Join(dir, "auth.token"))
	return lis, token, nil
}

// warnYolo is the server's share of warnMode: a server has no stdin of
// its own to warn about, but --yolo deserves the same loud line.
func warnYolo(mode permission.Mode) {
	if mode == permission.ModeYolo {
		fmt.Fprintln(os.Stderr, "hint: WARNING: --yolo: file edits and shell commands will run WITHOUT confirmation")
	}
}

// parseListen reads a unix:/path or tcp:host:port address; empty is the
// platform default under dir.
func parseListen(listen, dir string) (network, addr string, err error) {
	if listen == "" {
		network, addr = rpc.DefaultListen(dir)
		return network, addr, nil
	}
	network, addr, ok := strings.Cut(listen, ":")
	if !ok || (network != "unix" && network != "tcp") || addr == "" {
		return "", "", fmt.Errorf("--listen must be unix:/path or tcp:localhost:port, not %q", listen)
	}
	return network, addr, nil
}
