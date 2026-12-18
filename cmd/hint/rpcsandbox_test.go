package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mrYush/hint/internal/permission"
	"github.com/mrYush/hint/internal/rpc"
	"github.com/mrYush/hint/internal/shell"
	"github.com/mrYush/hint/pkg/agentapi"
)

func TestSandboxHostConsentBelongsToOneConnection(t *testing.T) {
	// A sibling file makes host execution observable even on hosts with a working sandbox.
	parent := t.TempDir()
	project := filepath.Join(parent, "project")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	const command = "echo ran >> ../host-marker"
	chat := &fakeChat{reply: func(int) string { return "done" }, call: func(n int) *agentapi.ToolCall {
		if n == 3 {
			return bashCallWithRuntime(command, "sandbox")(1)
		}
		if n%2 == 1 {
			return bashCall(command)(1)
		}
		return nil
	}}
	as, _, _, _ := testAssembly(t, chat, "")
	as.cwd = project
	as.opts.mode = permission.ModeYolo
	ctx := t.Context()
	eng, err := newEngine(ctx, as)
	if err != nil {
		t.Fatal(err)
	}
	defer eng.closeMCP()
	srv := &rpc.Server{Engine: eng, AllowHostShell: true}
	defer srv.Close()
	dial := func() *rpc.Client {
		peer, core := net.Pipe()
		go func() { _ = srv.ServeConn(ctx, core) }()
		cl, err := rpc.Dial(ctx, peer, "")
		if err != nil {
			t.Fatal(err)
		}
		return cl
	}
	owner := dial()
	defer func() { _ = owner.Close() }()
	peer := dial()
	defer func() { _ = peer.Close() }()
	session, err := owner.OpenSession(ctx, rpc.OpenOptions{Ephemeral: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := peer.AttachSession(ctx, session.ID); err != nil {
		t.Fatal(err)
	}
	request := func(cl *rpc.Client, action, cmd, token string) (rpc.SandboxStatus, error) {
		return cl.Sandbox(ctx, rpc.SandboxRequest{SessionID: session.ID, Action: action, Command: cmd, Token: token})
	}
	if status, err := request(owner, "host", "", ""); err != nil || !status.Host || strings.Contains(status.Text, "network blocked") || !strings.Contains(status.Text, "/sandbox on") {
		t.Fatalf("owner: %+v %v", status, err)
	}
	if status, err := request(peer, "status", "", ""); err != nil || status.Host {
		t.Fatalf("peer: %+v %v", status, err)
	}
	drive(t, peer, session.ID, "run the command")
	if _, err := os.Stat(filepath.Join(parent, "host-marker")); !os.IsNotExist(err) {
		t.Fatal("peer received host access", err)
	}
	drive(t, owner, session.ID, "require isolation for this command")
	if _, err := os.Stat(filepath.Join(parent, "host-marker")); !os.IsNotExist(err) {
		t.Fatal("explicit sandbox call used the session host grant", err)
	}
	drive(t, owner, session.ID, "run it")
	preview, err := shell.Sandbox(ctx, owner, session.ID, "/sandbox once "+command, "")
	if err != nil || preview.Token == "" || preview.Host {
		t.Fatal(preview, err)
	}
	status, err := shell.Sandbox(ctx, owner, session.ID, "/sandbox status", preview.Token)
	if err != nil || status.Token != preview.Token || status.Text != preview.Text || !strings.Contains(status.Text, "foreground shell") {
		t.Fatalf("status lost the pending confirmation: %+v, %v", status, err)
	}
	if sibling, err := request(peer, "status", "", ""); err != nil || sibling.Token != "" {
		t.Fatalf("another connection received the preview: %+v, %v", sibling, err)
	}
	if _, err := request(peer, "confirm", "", preview.Token); err == nil {
		t.Fatal("peer confirmed another connection's token")
	}
	if _, err := shell.Sandbox(ctx, owner, session.ID, "/sandbox confirm", status.Token); err != nil {
		t.Fatal(err)
	}
	if granted, err := request(owner, "status", "", ""); err != nil || granted.Token != "" || !strings.Contains(granted.Text, command) || !strings.Contains(granted.Text, "/sandbox on") {
		t.Fatalf("missing one-use grant: %+v, %v", granted, err)
	}
	if other, err := request(peer, "status", "", ""); err != nil || strings.Contains(other.Text, command) {
		t.Fatalf("other connection saw the grant: %+v, %v", other, err)
	}
	if _, err := request(owner, "confirm", "", preview.Token); err == nil {
		t.Fatal("preview was reusable")
	}
	drive(t, owner, session.ID, "one exact call")
	if used, err := request(owner, "status", "", ""); err != nil || strings.Contains(used.Text, command) {
		t.Fatalf("consumed grant still visible: %+v, %v", used, err)
	}
	drive(t, owner, session.ID, "no more host calls")
	b, err := os.ReadFile(filepath.Join(parent, "host-marker"))
	if err != nil || strings.Count(string(b), "ran") != 2 {
		t.Fatalf("host effects %q, %v", b, err)
	}
}

func TestSandboxServerOwnerCanDisableHost(t *testing.T) {
	as, _, _, _ := testAssembly(t, &fakeChat{}, "")
	_, cl := testEngine(t, as)
	ctx := context.Background()
	session, err := cl.OpenSession(ctx, rpc.OpenOptions{Ephemeral: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"host", "preview", "confirm"} {
		if _, err := cl.Sandbox(ctx, rpc.SandboxRequest{SessionID: session.ID, Action: action, Command: "echo ok"}); err == nil {
			t.Fatal("unexpected permission:", action)
		}
	}
}

func TestNativeSandboxThroughAttachedClient(t *testing.T) {
	if os.Getenv("HINT_TEST_CORE_SANDBOX") != "1" {
		t.Skip("requires a configured native Linux backend")
	}
	command := "sh -ec 'test ! -r private && cc main.c -o result && ./result && echo built'"
	chat := &fakeChat{reply: func(int) string { return "done" }, call: bashCall(command)}
	as, _, _, _ := testAssembly(t, chat, "")
	as.opts.mode = permission.ModeYolo
	if err := os.WriteFile(filepath.Join(as.cwd, "main.c"), []byte("int main(void){return 0;}"), 0600); err != nil {
		t.Fatal(err)
	}
	private := filepath.Join(as.cwd, "private")
	if err := os.WriteFile(private, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	as.denied = append(as.denied, private)
	_, cl := testEngine(t, as)
	view, err := cl.OpenSession(t.Context(), rpc.OpenOptions{Ephemeral: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cl.AttachSession(t.Context(), view.ID); err != nil {
		t.Fatal(err)
	}
	drive(t, cl, view.ID, "build offline")
	if got := toolResultText(t, chat); !strings.Contains(got, "built") {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(as.cwd, "result")); err != nil {
		t.Fatal(err)
	}
}

func TestSandboxHostConsentShowsExecutor(t *testing.T) {
	const command = "go test ./..."
	const always = `commands starting with "go test"`
	for _, tc := range []struct {
		name, runtime, executor, always string
		host, once                      bool
	}{
		{"default", "", "native sandbox", always, false, false},
		{"explicit isolation", "sandbox", "native sandbox", always, true, false},
		{"docker", "docker", "Docker VM", always, true, false},
		{"unknown", "unknown", "unsupported runtime", always, false, false},
		{"session host", "shell", "HOST", always, true, false},
		{"one command", "", "HOST once", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chat := &fakeChat{reply: func(int) string { return "done" }, call: bashCallWithRuntime(command, tc.runtime)}
			as, sio, _, _ := testAssembly(t, chat, "")
			as.opts.hostShell = tc.host
			ctx := t.Context()
			a, err := assemble(ctx, as, sio)
			if err != nil {
				t.Fatal(err)
			}
			defer a.close()
			if tc.once {
				preview, err := shell.Sandbox(ctx, a.client, a.sessionID, "/sandbox once "+command, "")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := shell.Sandbox(ctx, a.client, a.sessionID, "/sandbox confirm", preview.Token); err != nil {
					t.Fatal(err)
				}
			}
			turn, err := a.client.StartTurn(ctx, a.sessionID, "run it")
			if err != nil {
				t.Fatal(err)
			}
			var prompt *agentapi.PermissionRequest
			for ev := range turn.Events() {
				if ev.Permission != nil {
					prompt = ev.Permission
					if err := turn.Reply(ctx, prompt.CallID, permission.Deny); err != nil {
						t.Fatal(err)
					}
				}
			}
			if turn.Err() != nil || prompt == nil || prompt.OneShot || prompt.Scope != "" ||
				!strings.Contains(prompt.Summary, "· "+tc.executor+"]") ||
				prompt.Detail != command || prompt.Always != tc.always {
				t.Fatalf("unexpected permission prompt %+v (turn error %v)", prompt, turn.Err())
			}
		})
	}
}

func TestSandboxHostConsentExpiredWhileAwaitingPermission(t *testing.T) {
	const command = "echo approved"
	chat := &fakeChat{reply: func(int) string { return "done" }, call: bashCall(command)}
	as, sio, _, _ := testAssembly(t, chat, "")
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		a, err := assemble(ctx, as, sio)
		if err != nil {
			t.Fatal(err)
		}
		defer a.close()
		preview, err := shell.Sandbox(ctx, a.client, a.sessionID, "/sandbox once "+command, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := shell.Sandbox(ctx, a.client, a.sessionID, "/sandbox confirm", preview.Token); err != nil {
			t.Fatal(err)
		}
		// Expire the one-use grant during the prompt, before the prompt times out.
		time.Sleep(time.Minute)
		turn, err := a.client.StartTurn(ctx, a.sessionID, "run it")
		if err != nil {
			t.Fatal(err)
		}
		var prompted, rejected bool
		for e := range turn.Events() {
			if e.Permission != nil {
				prompted = strings.Contains(e.Permission.Summary, "HOST")
				time.Sleep(time.Minute)
				if err := turn.Reply(ctx, e.Permission.CallID, permission.Allow); err != nil {
					t.Fatal(err)
				}
			}
			if e.Result != nil {
				rejected = e.Result.IsError && strings.Contains(e.Result.Text(), "Shell approval expired")
			}
		}
		if turn.Err() != nil || !prompted || !rejected {
			t.Fatalf("HOST preview=%v, refused launch=%v, turn error=%v", prompted, rejected, turn.Err())
		}
	})
}

func TestSandboxHostConsentSurvivesOnlyFailedSessionSwitch(t *testing.T) {
	as, sio, _, _ := testAssembly(t, &fakeChat{}, "")
	as.opts.hostShell = true
	ctx := t.Context()
	a, err := assemble(ctx, as, sio)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	check := func(want bool) {
		t.Helper()
		status, err := shell.Sandbox(ctx, a.client, a.sessionID, "/sandbox status", "")
		if err != nil || status.Host != want {
			t.Fatalf("expected host=%v, got %+v, %v", want, status, err)
		}
	}
	check(true)
	if _, err := a.client.AttachSession(ctx, "missing"); err == nil {
		t.Fatal("attached to a missing session")
	}
	check(true)
	if _, err := a.client.ForkSession(ctx, rpc.ForkOptions{ID: a.sessionID, Turn: -1}); err == nil {
		t.Fatal("accepted a negative fork point")
	}
	check(true)
	if _, err := a.client.Sandbox(ctx, rpc.SandboxRequest{SessionID: a.sessionID, Action: "preview", Repo: "missing", Command: "echo test"}); err == nil {
		t.Fatal("accepted preview for an unknown repository")
	}
	check(true)
	if _, err := a.client.OpenSession(ctx, rpc.OpenOptions{Ephemeral: true}); err != nil {
		t.Fatal(err)
	}
	check(false)
}

func TestSandboxHostConsentResumeDefersToTUI(t *testing.T) {
	as, sio, _, _ := testAssembly(t, &fakeChat{}, "")
	as.opts.hostShell, as.opts.tui, as.opts.session = true, true, sessionResume
	a, err := assemble(t.Context(), as, sio)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	if a.hostShell || a.sessionID != "" || !a.opts.hostShell {
		t.Fatal("expected host request to wait for the initial picker")
	}
}
