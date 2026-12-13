//go:build darwin || windows || linux

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mrYush/hint/internal/permission"
	"github.com/mrYush/hint/internal/rpc"
	"github.com/mrYush/hint/pkg/agentapi"
)

// TestNativeShellAcceptance uses an explicit expectation so a missing backend
// cannot turn a release acceptance run into a successful skip.
func TestNativeShellAcceptance(t *testing.T) {
	switch mode := os.Getenv("HINT_TEST_NATIVE_SHELL"); mode {
	case "":
		t.Skip("set HINT_TEST_NATIVE_SHELL to required or unavailable on the target host")
	case "unavailable":
		t.Run("Unavailable", func(t *testing.T) { testShellRoutes(t, unavailableShell) })
	case "required":
		project := t.TempDir()
		probe := "./shellprobe"
		if runtime.GOOS == "windows" {
			probe = `.\shellprobe.exe`
		}
		build := exec.CommandContext(t.Context(), "go", "build", "-o", filepath.Join(project, probe), "./testdata/shellprobe")
		build.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build native probe: %v\n%s", err, out)
		}
		if runtime.GOOS == "windows" {
			t.Run("LauncherEnvironment", func(t *testing.T) {
				t.Setenv("HINT_TEST_HOST_ONLY", "host")
				cl, id := explicitSandbox.attach(t, project, "if defined HINT_TEST_HOST_ONLY (exit /b 1) else (set LOCALAPPDATA)")
				res := explicitSandbox.result(t, cl, id, permission.Allow)
				name, path, _ := strings.Cut(strings.TrimSpace(res.Text()), "=")
				if res.IsError || !strings.EqualFold(name, "LOCALAPPDATA") || !filepath.IsAbs(path) {
					t.Fatalf("expected a sandboxed shell with a profile directory: %s", res.Text())
				}
			})
		}
		t.Run("ProtectedWrite", func(t *testing.T) {
			private := filepath.Join(project, "reserved")
			if err := os.WriteFile(private, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			cl, id := explicitSandbox.attach(t, project, "echo changed > reserved", private)
			if res := explicitSandbox.result(t, cl, id, permission.Allow); !res.IsError || !strings.Contains(res.Text(), "protected") || !strings.Contains(res.Text(), "synchronization incomplete") {
				t.Fatalf("expected rejected publication, got %s", res.Text())
			}
			if data, err := os.ReadFile(private); err != nil || string(data) != "original" {
				t.Fatalf("protected content %q: %v", data, err)
			}
		})
		t.Run("Build", func(t *testing.T) { buildInShell(t, t.TempDir()) })
		t.Run("Isolation", func(t *testing.T) {
			testShellRoutes(t, func(t *testing.T, route shellRoute) {
				isolatedShell(t, project, probe, route)
			})
		})
		t.Run("LiveWorkspace", func(t *testing.T) { liveWorkspace(t, project, probe) })
		// Desktop PIDs are visible to the host. Linux has a separate PID namespace
		// and verifies tree lifetime in TestBubblewrapCancelReapsDetachedChild.
		if runtime.GOOS != "linux" {
			t.Run("Cancellation", func(t *testing.T) { canceledShell(t, project, probe) })
		}
	default:
		t.Fatalf("unknown HINT_TEST_NATIVE_SHELL value %q", mode)
	}
}

type shellRoute struct {
	mode     permission.Mode
	executor string
}

var explicitSandbox = shellRoute{mode: permission.ModeYolo, executor: "sandbox"}

// Omitting the runtime exercises the model's normal command path.
func testShellRoutes(t *testing.T, run func(*testing.T, shellRoute)) {
	t.Helper()
	for _, mode := range []permission.Mode{permission.ModeAsk, permission.ModeAutoEdit, permission.ModeYolo} {
		t.Run(mode.String(), func(t *testing.T) {
			run(t, shellRoute{mode: mode})
		})
	}
	t.Run("explicit", func(t *testing.T) {
		run(t, explicitSandbox)
	})
}

func TestNativeShellAcceptanceDenied(t *testing.T) {
	for _, mode := range []permission.Mode{permission.ModeAsk, permission.ModeAutoEdit} {
		t.Run(mode.String(), func(t *testing.T) {
			project := t.TempDir()
			route := shellRoute{mode: mode}
			cl, id := route.attach(t, project, "echo launched > started")
			res := route.result(t, cl, id, permission.Deny)
			if !res.IsError || !strings.Contains(res.Text(), "permission denied") {
				t.Fatalf("expected refusal before execution, got %+v", res)
			}
			if _, err := os.Stat(filepath.Join(project, "started")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected file after denial: %v", err)
			}
		})
	}
}

func (r shellRoute) attach(t *testing.T, project, command string, denied ...string) (*rpc.Client, string) {
	t.Helper()
	chat := &fakeChat{reply: func(int) string { return "done" }, call: bashCallWithRuntime(command, r.executor)}
	as, _, _, _ := testAssembly(t, chat, "")
	as.cwd, as.opts.mode = project, r.mode
	as.denied = append(as.denied, denied...)
	_, cl := testEngine(t, as)
	session, err := cl.OpenSession(t.Context(), rpc.OpenOptions{Ephemeral: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cl.AttachSession(t.Context(), session.ID); err != nil {
		t.Fatal(err)
	}
	return cl, session.ID
}

func (r shellRoute) result(t *testing.T, cl *rpc.Client, session string, decision permission.Decision) agentapi.ToolResult {
	t.Helper()
	turn, err := cl.StartTurn(t.Context(), session, "run fixture")
	if err != nil {
		t.Fatal(err)
	}
	var result *agentapi.ToolResult
	prompted := false
	for ev := range turn.Events() {
		if ev.Kind == agentapi.EventPermission {
			req := ev.Permission
			if prompted || r.mode == permission.ModeYolo || req == nil || req.Tool != "bash" ||
				req.Class != agentapi.ClassExecute || !strings.Contains(req.Summary, "· native sandbox]") {
				t.Fatalf("unexpected permission prompt in %s: %+v", r.mode, req)
			}
			prompted = true
			if err := turn.Reply(t.Context(), req.CallID, decision); err != nil {
				t.Fatal(err)
			}
		}
		if ev.Kind == agentapi.EventToolStart && (decision == permission.Deny || (!prompted && r.mode != permission.ModeYolo)) {
			t.Fatal("command started without approval")
		}
		if ev.Kind == agentapi.EventToolEnd {
			result = ev.Result
		}
	}
	if !prompted && r.mode != permission.ModeYolo {
		t.Fatalf("missing execute prompt in %s", r.mode)
	}
	if turn.Err() != nil || result == nil || result.Name != "bash" {
		t.Fatalf("expected a bash result, got %+v (turn error %v)", result, turn.Err())
	}
	return *result
}

func unavailableShell(t *testing.T, route shellRoute) {
	project := t.TempDir()
	cl, id := route.attach(t, project, "echo launched > started")
	status, err := cl.Sandbox(t.Context(), rpc.SandboxRequest{SessionID: id, Action: "status"})
	if err != nil || status.Host || !strings.Contains(strings.ToLower(status.Text), "unavailable") {
		t.Fatalf("expected unavailable backend: %+v, %v", status, err)
	}
	res := route.result(t, cl, id, permission.Allow)
	if !res.IsError || !strings.Contains(res.Text(), "sandbox unavailable") || !strings.Contains(res.Text(), "did not start") {
		t.Fatalf("expected refusal before execution, got %+v", res)
	}
	if _, err := os.Stat(filepath.Join(project, "started")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected host effect: %v", err)
	}
}

// buildInShell provides an offline native compiler without granting access to the host SDK.
func buildInShell(t *testing.T, project string) {
	t.Helper()
	filename, command := "compile", "./compile"
	if runtime.GOOS == "windows" {
		filename, command = "compile.exe", `.\compile.exe`
	}
	toolDir, err := exec.CommandContext(t.Context(), "go", "env", "GOTOOLDIR").Output()
	if err != nil {
		t.Fatal(err)
	}
	compiler, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(toolDir)), filename))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(project, filename), compiler, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(project, "library.go"), []byte("package library\nfunc Answer() int { return 42 }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cl, id := explicitSandbox.attach(t, project, command+" -pack -o library.a library.go")
	if res := explicitSandbox.result(t, cl, id, permission.Allow); res.IsError {
		t.Fatal(res.Text())
	}
	artifact, err := os.ReadFile(filepath.Join(project, "library.a"))
	if err != nil || !bytes.HasPrefix(artifact, []byte("!<arch>\n")) {
		t.Fatalf("expected a compiled Go archive, got %d bytes, %v", len(artifact), err)
	}
}

func isolatedShell(t *testing.T, project, probe string, route shellRoute) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
	}()
	address := listener.Addr().String()
	control, err := net.DialTimeout("tcp4", address, time.Second)
	if err != nil {
		t.Fatalf("host listener control: %v", err)
	}
	if err := control.Close(); err != nil {
		t.Fatal(err)
	}

	v6, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Fatalf("IPv6 control: %v", err)
	}
	defer func() {
		if err := v6.Close(); err != nil {
			t.Error(err)
		}
	}()
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("UDP control: %v", err)
	}
	defer func() {
		if err := udp.Close(); err != nil {
			t.Error(err)
		}
	}()
	if _, err = udp.WriteTo([]byte("control"), udp.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	packet := make([]byte, 64)
	if err = udp.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if n, _, e := udp.ReadFrom(packet); e != nil || string(packet[:n]) != "control" {
		t.Fatalf("UDP listener did not receive control: %v", e)
	}
	private := filepath.Join(project, "private")
	outside := filepath.Join(t.TempDir(), "outside")
	// Each route must publish its own parent and child results.
	input := t.Name()
	for path, content := range map[string]string{
		private: "protected", outside: "protected",
		filepath.Join(project, "allowed"):        input,
		filepath.Join(project, "outside-path"):   outside,
		filepath.Join(project, "protected-path"): private,
		filepath.Join(project, ".env"):           "hidden",
		filepath.Join(project, "endpoint"):       address,
		filepath.Join(project, "endpoint6"):      v6.Addr().String(),
		filepath.Join(project, "datagram"):       udp.LocalAddr().String(),
	} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cl, id := route.attach(t, project, probe+" check", private)
	res := route.result(t, cl, id, permission.Allow)
	if res.IsError {
		t.Fatalf("native execution required: %s", res.Text())
	}
	if err = udp.SetReadDeadline(time.Now().Add(250 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, _, e := udp.ReadFrom(packet); !errors.Is(e, os.ErrDeadlineExceeded) {
		t.Fatalf("unexpected UDP delivery or listener error: %v", e)
	}
	for path, want := range map[string]string{
		private: "protected", outside: "protected",
		filepath.Join(project, "check.result"): input,
		filepath.Join(project, "child.result"): input,
	} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("%s: got %q, want %q (error %v)", path, got, want, err)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(outside), "created")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected outside file: %v", err)
	}
}

func checkPrivateScratch(project string) error {
	return filepath.WalkDir(project, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(entry.Name(), "hint-private-scratch-") {
			return fmt.Errorf("private scratch file was published to %s", path)
		}
		return err
	})
}

func liveWorkspace(t *testing.T, project, probe string) {
	cl, id := explicitSandbox.attach(t, project, probe+" live", filepath.Join(project, "late-private"))
	generated := filepath.Join(project, "generated")
	replies := []struct{ name, content string }{
		{"late-private", "new private data"},
		{"editor-with-lookup", "after a miss"},
		{"editor-without-lookup", "first read"},
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	editor := make(chan error, 1)
	go func() {
		tick := time.NewTicker(25 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				editor <- ctx.Err()
				return
			case <-tick.C:
				data, err := os.ReadFile(generated)
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					editor <- err
					return
				}
				if string(data) == "first edit" {
					if err := checkPrivateScratch(project); err != nil {
						editor <- err
						return
					}
					// Give a hidden file an ordinary second name before the visible editor replies.
					hidden := filepath.Join(project, ".link-source")
					if err := os.WriteFile(hidden, []byte("private fixture"), 0600); err != nil {
						editor <- err
						return
					}
					if err := os.Link(hidden, filepath.Join(project, "alias-private")); err != nil {
						editor <- err
						return
					}
					// Publish only closed files, even if a scan runs between writes.
					tmp := filepath.Join(project, ".editor-pending")
					for _, reply := range replies {
						if err := os.WriteFile(tmp, []byte(reply.content), 0600); err != nil {
							editor <- err
							return
						}
						if err := os.Rename(tmp, filepath.Join(project, reply.name)); err != nil {
							editor <- err
							return
						}
					}
					editor <- nil
					return
				}
			}
		}
	}()
	result := explicitSandbox.result(t, cl, id, permission.Allow)
	cancel()
	if err := <-editor; err != nil || !result.IsError || !strings.Contains(result.Text(), "fixture failed after the editor observed the write") {
		t.Fatalf("live workspace exchange: editor %v, command %q", err, result.Text())
	}
	if data, err := os.ReadFile(generated); err != nil || string(data) != "first edit" {
		t.Fatalf("completed write after command failure: %q, error %v", data, err)
	}
	for _, reply := range replies {
		if data, err := os.ReadFile(filepath.Join(project, reply.name)); err != nil || string(data) != reply.content {
			t.Errorf("editor file %s after command failure: %q, error %v", reply.name, data, err)
		}
	}
	if err := checkPrivateScratch(project); err != nil {
		t.Error(err)
	}
}

func canceledShell(t *testing.T, project, probe string) {
	cl, id := explicitSandbox.attach(t, project, probe+" wait")
	startup, stopStartup := context.WithTimeout(t.Context(), 30*time.Second)
	defer stopStartup()
	turn, err := cl.StartTurn(startup, id, "start child and wait")
	if err != nil {
		t.Fatal(err)
	}
	events := turn.Events()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	var parent, child int
	for child == 0 {
		select {
		case <-startup.Done():
			t.Fatal("waiting for parent and child to start:", startup.Err())
		case ev, open := <-events:
			if !open || ev.Kind == agentapi.EventToolEnd {
				t.Fatalf("shell exited before child readiness: %+v", ev.Result)
			}
		case <-tick.C:
			data, err := os.ReadFile(filepath.Join(project, "pids"))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := fmt.Sscan(string(data), &parent, &child); err != nil || parent <= 1 || child <= 1 || parent == child {
				t.Fatalf("invalid process IDs %q: %v", data, err)
			}
		}
	}
	for _, pid := range []int{parent, child} {
		if gone, err := processExited(pid); err != nil || gone {
			t.Fatalf("expected live fixture process %d: gone=%v err=%v", pid, gone, err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	if err := turn.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	for events != nil {
		select {
		case <-ctx.Done():
			t.Fatal("waiting for turn cancellation:", ctx.Err())
		case _, open := <-events:
			if !open {
				events = nil
			}
		}
	}
	if turn.Err() != nil || turn.FinishReason() != agentapi.FinishCanceled {
		t.Fatalf("turn ended with %s, error %v", turn.FinishReason(), turn.Err())
	}
	for _, pid := range []int{parent, child} {
		for {
			gone, err := processExited(pid)
			if err != nil {
				t.Fatal(err)
			}
			if gone {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatalf("fixture process %d survived cancellation", pid)
			case <-tick.C:
			}
		}
	}
}
