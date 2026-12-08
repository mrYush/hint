package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mrYush/hint/internal/console"
	"github.com/mrYush/hint/internal/permission"
	"github.com/mrYush/hint/internal/rpc"
	"github.com/mrYush/hint/internal/shell"
	"github.com/mrYush/hint/internal/tool"
	"github.com/mrYush/hint/internal/tool/builtin"
	"github.com/mrYush/hint/pkg/agentapi"
)

func TestFileUndoAfterRestart(t *testing.T) {
	for _, git := range []bool{false, true} {
		for _, scenario := range []string{"normal", "manual edit", "interrupted"} {
			t.Run(fmt.Sprintf("git=%v/%s", git, scenario), func(t *testing.T) {
				checkUndoAfterRestart(t, git, scenario)
			})
		}
	}
}

func checkUndoAfterRestart(t *testing.T, git bool, scenario string) {
	t.Helper()
	chat := &fakeChat{reply: func(int) string { return "done" }, call: func(n int) *agentapi.ToolCall {
		switch n {
		case 1:
			return &agentapi.ToolCall{ID: "a", Name: "edit_file", Arguments: []byte(`{"path":"existing","old_str":"mine","new_str":"first"}`)}
		case 2:
			return &agentapi.ToolCall{ID: "b", Name: "edit_file", Arguments: []byte(`{"path":"existing","old_str":"first","new_str":"second"}`)}
		case 3:
			return &agentapi.ToolCall{ID: "c", Name: "write_file", Arguments: []byte(`{"path":"new","content":"generated"}`)}
		}
		return nil
	}}
	as, _, _, _ := testAssembly(t, chat, "")
	as.opts.mode = permission.ModeAutoEdit
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(as.cwd, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name, body string) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(as.cwd, name))
		if err != nil || string(b) != body {
			t.Fatalf("%s = %q (%v)", name, b, err)
		}
	}
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = as.cwd
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git: %s: %v", out, err)
		}
		return string(out)
	}
	var index string
	if git {
		runGit("init", "-q")
		write("existing", "staged\n")
		runGit("add", "existing")
		index = runGit("ls-files", "--stage")
	}
	write("existing", "mine\n")
	ctx := context.Background()
	_, cl, stop := testEngineServer(t, as)
	v, err := cl.OpenSession(ctx, rpc.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	drive(t, cl, v.ID, "edit twice and create a file")
	check("existing", "second\n")
	check("new", "generated")
	recorded, err := cl.AttachSession(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	stop()
	eng, cl, stop := testEngineServer(t, as)
	if _, err := cl.AttachSession(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	report, err := shell.Undo(ctx, cl, v.ID, []string{"1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	summary, token := report.Text, report.Confirmation
	if token == "" || !strings.Contains(summary, "+mine") || !strings.Contains(summary, "-second") || !strings.Contains(summary, "remove created file") {
		t.Fatalf("preview: %v", report)
	}
	check("existing", "second\n")
	if _, err := shell.Undo(ctx, cl, v.ID, []string{"confirm"}, "wrong"); err == nil {
		t.Fatal("accepted wrong token")
	}
	if scenario == "interrupted" {
		interrupted, cancel := context.WithCancel(ctx)
		defer cancel()
		observed := cancelAfterRestore{interrupted, filepath.Join(as.cwd, "existing"), "mine\n", cancel}
		partial, err := eng.liveSession(v.ID).Undo(observed, rpc.UndoRequest{SessionID: v.ID, Confirm: token})
		if err != nil || !partial.Incomplete || !strings.Contains(partial.Text, `"existing": restored`) || !strings.Contains(partial.Text, "Preview") {
			t.Fatal(partial, err)
		}
		check("new", "generated")
		stop()
		_, cl = testEngine(t, as)
		if _, err := cl.AttachSession(ctx, v.ID); err != nil {
			t.Fatal(err)
		}
		resumed, err := shell.Undo(ctx, cl, v.ID, []string{"1"}, "")
		if err != nil || resumed.Confirmation == "" || !strings.Contains(resumed.Text, `"existing": restored`) {
			t.Fatal(resumed, err)
		}
		token = resumed.Confirmation
	}
	if scenario == "manual edit" {
		write("new", "manual")
	}
	result, err := shell.Undo(ctx, cl, v.ID, []string{"confirm"}, token)
	if err != nil {
		t.Fatal(err)
	}
	check("existing", "mine\n")
	info, err := os.Stat(filepath.Join(as.cwd, "existing"))
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0700) {
		t.Fatalf("mode: %v (%v)", info, err)
	}
	if scenario == "manual edit" {
		check("new", "manual")
		if !strings.Contains(result.Text, "conflict") {
			t.Fatalf("missing conflict: %v", result)
		}
	} else if _, err := os.Stat(filepath.Join(as.cwd, "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created file not removed: %v", err)
	}
	if git && runGit("ls-files", "--stage") != index {
		t.Fatal("restore changed the Git index")
	}
	after, err := cl.AttachSession(ctx, v.ID)
	if err != nil || !reflect.DeepEqual(after.Messages, recorded.Messages) {
		t.Fatalf("conversation changed: %v", err)
	}
	if _, err := shell.Undo(ctx, cl, v.ID, []string{"confirm"}, token); err == nil {
		t.Fatal("token was reusable")
	}
	ephemeral, err := cl.OpenSession(ctx, rpc.OpenOptions{Ephemeral: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := shell.Undo(ctx, cl, ephemeral.ID, nil, ""); err == nil {
		t.Fatal("ephemeral session accepted undo")
	}
}

func TestRestoreBeforeMessageAcrossRestart(t *testing.T) {
	ctx := t.Context()
	chat := &fakeChat{reply: func(int) string { return "done" }, call: func(n int) *agentapi.ToolCall {
		switch n {
		case 1:
			return &agentapi.ToolCall{ID: "a", Name: "write_file", Arguments: []byte(`{"path":"notes","content":"first"}`)}
		case 3:
			return &agentapi.ToolCall{ID: "b", Name: "write_file", Arguments: []byte(`{"path":"notes","content":"middle"}`)}
		case 5:
			return &agentapi.ToolCall{ID: "c", Name: "write_file", Arguments: []byte(`{"path":"notes","content":"last"}`)}
		case 6:
			return &agentapi.ToolCall{ID: "d", Name: "write_file", Arguments: []byte(`{"path":"extra","content":"stay"}`)}
		}
		return nil
	}}
	as, _, _, _ := testAssembly(t, chat, "")
	as.opts.mode = permission.ModeAutoEdit
	_, cl, stop := testEngineServer(t, as)
	view, err := cl.OpenSession(ctx, rpc.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 3; n++ {
		turn, err := cl.StartTurn(ctx, view.ID, fmt.Sprintf("edit %d", n))
		if err != nil {
			t.Fatal(err)
		}
		for range turn.Events() {
		}
		if turn.Err() != nil || turn.RecordedTurn != n {
			t.Fatalf("turn %d: %d (%v)", n, turn.RecordedTurn, turn.Err())
		}
	}
	stop()
	_, cl = testEngine(t, as)
	view, err = cl.AttachSession(ctx, view.ID)
	if err != nil || view.TotalTurns != 3 {
		t.Fatalf("attach: %v %v", view, err)
	}
	before := rpc.UndoRequest{SessionID: view.ID, BeforeTurn: 2}
	preview, err := cl.Undo(ctx, before)
	if err != nil || len(preview.Files) != 2 || preview.Confirmation == "" || !strings.Contains(preview.Files[0].Detail, "+first") || strings.Contains(preview.Files[0].Detail, "middle") {
		t.Fatal(preview, err)
	}
	if _, err := cl.Undo(ctx, rpc.UndoRequest{SessionID: view.ID, Confirm: preview.Confirmation}); err == nil {
		t.Fatal("accepted missing selection")
	}
	preview, err = cl.Undo(ctx, before)
	if err != nil || len(preview.Files) != 2 {
		t.Fatal(preview, err)
	}
	confirm := rpc.UndoRequest{SessionID: view.ID, Confirm: preview.Confirmation, Files: []int{preview.Files[0].ID}}
	result, err := cl.Undo(ctx, confirm)
	if err != nil || !strings.Contains(result.Text, "restored") {
		t.Fatal(result, err)
	}
	for name, want := range map[string]string{"notes": "first", "extra": "stay"} {
		data, err := os.ReadFile(filepath.Join(as.cwd, name))
		if err != nil || string(data) != want {
			t.Fatalf("%s = %q, %v", name, data, err)
		}
	}
	if _, err := cl.Undo(ctx, confirm); err == nil {
		t.Fatal("reused confirmation")
	}
	after, err := cl.AttachSession(ctx, view.ID)
	if err != nil || !reflect.DeepEqual(after.Messages, view.Messages) {
		t.Fatalf("transcript changed: %v", err)
	}
}

func TestFileUndoConsecutiveTurnsAcrossRestart(t *testing.T) {
	ctx := t.Context()
	chat := &fakeChat{reply: func(int) string { return "done" }, call: func(n int) *agentapi.ToolCall {
		switch n {
		case 1:
			return &agentapi.ToolCall{ID: "first", Name: "write_file", Arguments: []byte(`{"path":"file","content":"first"}`)}
		case 3:
			return &agentapi.ToolCall{ID: "second", Name: "write_file", Arguments: []byte(`{"path":"file","content":"second"}`)}
		}
		return nil
	}}
	as, _, _, _ := testAssembly(t, chat, "")
	as.opts.mode = permission.ModeAutoEdit
	_, cl, stop := testEngineServer(t, as)
	view, err := cl.OpenSession(ctx, rpc.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	drive(t, cl, view.ID, "first edit")
	drive(t, cl, view.ID, "second edit")
	undo := func(turn string) {
		t.Helper()
		preview, err := shell.Undo(ctx, cl, view.ID, []string{turn}, "")
		if err != nil || preview.Confirmation == "" {
			t.Fatalf("preview %s: %+v, %v", turn, preview, err)
		}
		result, err := shell.Undo(ctx, cl, view.ID, []string{"confirm"}, preview.Confirmation)
		if err != nil || result.Incomplete || !strings.Contains(result.Text, "restored") {
			t.Fatalf("undo %s: %+v, %v", turn, result, err)
		}
	}
	undo("2")
	path := filepath.Join(as.cwd, "file")
	if data, err := os.ReadFile(path); err != nil || string(data) != "first" {
		t.Fatalf("first version = %q, %v", data, err)
	}
	stop()
	_, cl = testEngine(t, as)
	if _, err := cl.AttachSession(ctx, view.ID); err != nil {
		t.Fatal(err)
	}
	undo("1")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created file remains: %v", err)
	}
}

// cancelAfterRestore interrupts confirmation once the first selected file has been restored.
type cancelAfterRestore struct {
	context.Context
	path, content string
	stop          context.CancelFunc
}

func (c cancelAfterRestore) Err() error {
	if data, err := os.ReadFile(c.path); err == nil && string(data) == c.content {
		c.stop()
	}
	return c.Context.Err()
}

func TestFileUndoWriteAfterLeaseChange(t *testing.T) {
	as, _, _, _ := testAssembly(t, &fakeChat{}, "")
	eng, cl := testEngine(t, as)
	view, err := cl.OpenSession(t.Context(), rpc.OpenOptions{Ephemeral: true})
	if err != nil {
		t.Fatal(err)
	}
	s := eng.liveSession(view.ID)
	base, _, err := s.workspace.ToolRoot("")
	if err != nil {
		t.Fatal(err)
	}
	// Change the workspace after a real write but before its result is published.
	routed := repoRoutedTool{Tool: builtin.NewWriteFile(base), session: s, factory: func(root tool.Root, _ ...builtin.Option) agentapi.Tool {
		return builtin.NewWriteFile(root, builtin.WithFileWriter(func(_ tool.Root, abs string, data []byte, _ *string, _ bool) error {
			if err := os.WriteFile(abs, data, 0600); err != nil {
				return err
			}
			if _, err := s.workspace.AttachLocal(t.TempDir(), "extra"); err != nil {
				t.Fatal(err)
			}
			return nil
		}))
	}}
	res, err := routed.Run(t.Context(), "call", json.RawMessage(`{"path":"private-name","content":"private-body"}`))
	if err != nil || res.IsError || res.Notice != res.Text() || !strings.Contains(res.Notice, "Do not repeat") || strings.Contains(res.Text(), "private") {
		t.Fatalf("result = %+v, %v", res, err)
	}
	if data, err := os.ReadFile(filepath.Join(as.cwd, "private-name")); err != nil || string(data) != "private-body" {
		t.Fatalf("committed file = %q, %v", data, err)
	}
}

type noticeTestTool struct{ registryTestTool }

func (noticeTestTool) Run(_ context.Context, id string, _ json.RawMessage) (agentapi.ToolResult, error) {
	result := agentapi.TextResult(id, "mcp_test.echo", "applied")
	result.Notice = "File edit applied. Do not repeat this edit."
	return result, nil
}

func TestFileUndoToolNoticeReachesTerminal(t *testing.T) {
	chat := &fakeChat{reply: func(int) string { return "done" }, call: func(n int) *agentapi.ToolCall {
		if n == 1 {
			return &agentapi.ToolCall{ID: "call", Name: "mcp_test.echo", Arguments: []byte(`{}`)}
		}
		return nil
	}}
	as, _, _, _ := testAssembly(t, chat, "")
	eng, cl := testEngine(t, as)
	if err := eng.registry.Register(noticeTestTool{}); err != nil {
		t.Fatal(err)
	}
	view, err := cl.OpenSession(t.Context(), rpc.OpenOptions{Ephemeral: true})
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	res, err := shell.RunTurn(t.Context(), cl, view.ID, "run", termSink{err: &stderr})
	if err != nil || res.Answer != "done" || strings.Count(stderr.String(), "Do not repeat this edit.") != 1 {
		t.Fatalf("result = %+v, %v, stderr = %q", res, err, stderr.String())
	}
}

func TestPlainREPLRequiresFreshPreviewAfterSessionOrTurn(t *testing.T) {
	for _, action := range []string{"/new", "another turn"} {
		t.Run(action, func(t *testing.T) {
			chat := &fakeChat{reply: func(int) string { return "done" }, call: func(n int) *agentapi.ToolCall {
				if n == 1 {
					return &agentapi.ToolCall{ID: "first", Name: "write_file", Arguments: []byte(`{"path":"file","content":"keep"}`)}
				}
				return nil
			}}
			as, sio, _, stderr := testAssembly(t, chat, "edit\n/undo\n"+action+"\n/undo confirm\n/exit\n")
			as.opts.session = sessionNew
			as.opts.mode = permission.ModeAutoEdit
			a, err := assemble(t.Context(), as, sio)
			if err != nil {
				t.Fatal(err)
			}
			defer a.close()
			if err := a.repl(t.Context(), nil); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(stderr.String(), "run /undo to preview file edits first") {
				t.Fatal(stderr.String())
			}
			if data, err := os.ReadFile(filepath.Join(as.cwd, "file")); err != nil || string(data) != "keep" {
				t.Fatal(string(data), err)
			}
		})
	}
}

// interruptingEngine lets the plain REPL receive Ctrl-C after the core accepts confirmation.
type interruptingEngine struct {
	rpc.Engine
	signals chan os.Signal
}

func (e interruptingEngine) Open(ctx context.Context, opts rpc.OpenOptions) (rpc.Session, error) {
	session, err := e.Engine.Open(ctx, opts)
	if err != nil {
		return nil, err
	}
	return interruptingSession{session, e.signals}, nil
}

type interruptingSession struct {
	rpc.Session
	signals chan os.Signal
}

func (s interruptingSession) Undo(ctx context.Context, req rpc.UndoRequest) (rpc.UndoResult, error) {
	if req.Confirm == "" {
		return rpc.UndoResult{Confirmation: "preview", Text: "two files"}, nil
	}
	s.signals <- os.Interrupt
	<-ctx.Done()
	return rpc.UndoResult{Incomplete: true, Text: "first restored; preview the remaining files."}, nil
}

func TestPlainREPLUndoShowsPartialReportOnInterrupt(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	as, sio, _, stderr := testAssembly(t, &fakeChat{}, "/undo\n/undo confirm\n/exit\n")
	eng, err := newEngine(ctx, as)
	if err != nil {
		t.Fatal(err)
	}
	defer eng.closeMCP()
	signals := make(chan os.Signal, 1)
	srv := &rpc.Server{Engine: interruptingEngine{eng, signals}}
	peer, core := net.Pipe()
	go func() { _ = srv.ServeConn(ctx, core) }()
	defer srv.Close()
	cl, err := rpc.Dial(ctx, peer, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cl.Close() }()
	view, err := cl.OpenSession(ctx, rpc.OpenOptions{Ephemeral: true})
	if err != nil {
		t.Fatal(err)
	}
	a := app{io: sio, lines: console.NewLineReader(sio.in), client: cl, sessionID: view.ID}
	if err := a.repl(ctx, signals); err != nil || !strings.Contains(stderr.String(), "first restored; preview the remaining files.") || a.undoToken != "" {
		t.Fatal(stderr.String(), err)
	}
}

func TestPlainREPLUndoConfirmation(t *testing.T) {
	chat := &fakeChat{reply: func(int) string { return "done" }, call: func(n int) *agentapi.ToolCall {
		if n == 1 {
			return &agentapi.ToolCall{ID: "a", Name: "write_file", Arguments: []byte(`{"path":"created","content":"sample"}`)}
		}
		return nil
	}}
	as, sio, _, stderr := testAssembly(t, chat, "create a file\n/undo\n/undo confirm\n/exit\n")
	as.opts.session = sessionNew
	as.opts.mode = permission.ModeAutoEdit
	a, err := assemble(t.Context(), as, sio)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	if err := a.repl(t.Context(), make(chan os.Signal, 1)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "Enter /undo confirm") || !strings.Contains(stderr.String(), `"created": restored`) {
		t.Fatal(stderr.String())
	}
	if _, err := os.Stat(filepath.Join(as.cwd, "created")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
