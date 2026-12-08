package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/mrYush/hint/internal/rpc"
	"github.com/mrYush/hint/pkg/agentapi"
)

func (s *fakeSession) Undo(ctx context.Context, req rpc.UndoRequest) (rpc.UndoResult, error) {
	if s.eng.undo != nil {
		return s.eng.undo(ctx, req)
	}
	if req.BeforeTurn == 5 {
		return rpc.UndoResult{Text: "review", Confirmation: "range", Files: []rpc.UndoFile{{ID: 7, Label: "one", Detail: "first diff"}, {ID: 11, Label: "two", Detail: "second diff"}}}, nil
	}
	if req.Confirm == "range" {
		return rpc.UndoResult{Text: fmt.Sprintf("restored selection %v", req.Files)}, nil
	}
	if req.Confirm == "ticket" {
		return rpc.UndoResult{Text: "file restored"}, nil
	}
	return rpc.UndoResult{Text: "file diff", Confirmation: "ticket"}, nil
}

func TestBrowseRestoreSelectConfirmAndCancel(t *testing.T) {
	h := newHarness(t, &fakeEngine{}, Options{History: []agentapi.Message{agentapi.UserMessage("older prompt"), agentapi.UserMessage("later prompt")}, TotalTurns: 6})
	open := func() {
		h.run(h.press("esc", "g", "r"))
		if h.m.restore == nil || !strings.Contains(h.view(), "first diff") {
			t.Fatal(h.view())
		}
	}
	open()
	h.press("esc")
	if h.m.restore != nil || len(h.m.entries) != 2 {
		t.Fatal(h.view())
	}
	open()
	h.press(" ", "down", " ")
	if cmd := h.press("y"); cmd != nil || h.m.restore == nil {
		t.Fatal("accepted empty selection")
	}
	h.press(" ")
	if !strings.Contains(h.view(), "second diff") {
		t.Fatal(h.view())
	}
	h.run(h.press("y"))
	if h.m.restore != nil || !strings.Contains(h.view(), "restored selection [11]") {
		t.Fatal(h.view())
	}
	h.m.busy = true
	if cmd := h.press("esc", "g", "r"); cmd != nil {
		t.Fatal("restore offered during a turn")
	}
}

func TestRestoreIgnoresInheritedAndUnnumberedMessages(t *testing.T) {
	msgs := []agentapi.Message{agentapi.UserMessage("parent"), agentapi.UserMessage("own")}
	entries := fromHistory(msgs, 2, &rpc.Parent{Turn: 1})
	if entries[0].recordedTurn != 0 || entries[1].recordedTurn != 2 {
		t.Fatal(entries)
	}
	entries = fromHistory(msgs, 0, nil)
	if entries[0].recordedTurn != 0 || entries[1].recordedTurn != 0 {
		t.Fatal(entries)
	}
}

func TestUndoCommandPreviewConfirmAndBusy(t *testing.T) {
	h := newHarness(t, &fakeEngine{}, Options{})
	h.run(h.submit("/undo 2"))
	if !strings.Contains(h.view(), "/undo confirm") {
		t.Fatal(h.view())
	}
	h.run(h.submit("/undo confirm"))
	if !strings.Contains(h.view(), "file restored") {
		t.Fatal(h.view())
	}
	h.m.busy = true
	if cmd := h.submit("/undo"); cmd != nil {
		t.Fatal("busy session accepted /undo")
	}
}

func TestRestoreAndSessionSwitchAreMutuallyExclusive(t *testing.T) {
	msgs := []agentapi.Message{agentapi.UserMessage("question")}
	h := newHarness(t, &fakeEngine{}, Options{History: msgs, TotalTurns: 5})
	source := h.m.sessionID
	h.eng.sessions[source].msgs = msgs

	preview := h.press("esc", "r")
	if preview == nil || !h.m.busy {
		t.Fatal("expected a pending message preview")
	}
	if cmd := h.press("esc", "f"); cmd != nil || h.m.sel == noSelection {
		t.Fatal("fork accepted while preview was pending")
	}
	h.run(preview)
	if h.m.restore == nil || h.m.busy {
		t.Fatal("preview was lost after attempting to fork")
	}
	confirm := h.press("y")
	if confirm == nil || !h.m.busy {
		t.Fatal("expected a pending confirmation")
	}
	if cmd := h.press("f"); cmd != nil || h.m.sessionID != source || !h.m.busy {
		t.Fatal("fork accepted while confirmation was pending")
	}
	h.run(confirm)
	h.m.undoToken = "old-session-token"
	change := h.press("g", "f")
	if change == nil || !h.m.busy {
		t.Fatal("expected a pending fork")
	}
	if cmd := h.press("esc", "g", "r"); cmd != nil {
		t.Fatal("message restore accepted while fork was pending")
	}
	h.press("esc")
	if cmd := h.submit("/undo confirm"); cmd != nil {
		t.Fatal("/undo accepted while fork was pending")
	}
	h.run(change)
	if h.m.sessionID == source || h.m.busy || h.m.undoToken != "" || h.m.restore != nil {
		t.Fatal("fork retained source session state")
	}
}

func TestSessionChangeFailureAllowsAnotherUndo(t *testing.T) {
	msgs := []agentapi.Message{agentapi.UserMessage("question")}
	// Only the client has a question, so the core rejects the fork.
	h := newHarness(t, &fakeEngine{}, Options{History: msgs, TotalTurns: 5})
	h.run(h.press("esc", "f"))
	if h.m.busy || h.m.status == "" {
		t.Fatal("failed fork did not release the session")
	}
	h.run(h.press("esc", "r"))
	if h.m.restore == nil {
		t.Fatal("cannot restore after a failed fork")
	}
}

func TestInterruptedConfirmationOffersFreshPreview(t *testing.T) {
	for _, kind := range []string{"turn", "message"} {
		t.Run(kind, func(t *testing.T) {
			msgs := []agentapi.Message{agentapi.UserMessage("question")}
			h := newHarness(t, &fakeEngine{}, Options{History: msgs, TotalTurns: 5})
			if kind == "message" {
				h.run(h.press("esc", "r"))
			} else {
				h.run(h.submit("/undo 2"))
			}
			// Dropping the RPC connection leaves the client without a final restore report.
			if err := h.m.cl.Close(); err != nil {
				t.Fatal(err)
			}
			if kind == "message" {
				h.run(h.press("y"))
			} else {
				h.run(h.submit("/undo confirm"))
			}
			if h.m.busy || h.m.restore != nil || !strings.Contains(h.m.entries[len(h.m.entries)-1].text, "Preview the same "+kind+" again") {
				t.Fatal(h.view())
			}
		})
	}
}

func TestCtrlCShowsPartialFileRestore(t *testing.T) {
	started := make(chan struct{})
	const report = "first restored; preview the remaining files."
	eng := &fakeEngine{undo: func(ctx context.Context, req rpc.UndoRequest) (rpc.UndoResult, error) {
		if req.Confirm == "" {
			return rpc.UndoResult{Confirmation: "preview", Text: "two files"}, nil
		}
		close(started)
		<-ctx.Done()
		return rpc.UndoResult{Text: report, Incomplete: true}, nil
	}}
	h := newHarness(t, eng, Options{})
	h.run(h.submit("/undo"))
	confirm := h.submit("/undo confirm")
	if confirm == nil {
		t.Fatal("missing confirmation")
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- confirm() }()
	select {
	case <-started:
	case <-time.After(turnTimeout):
		t.Fatal("confirmation did not start")
	}
	h.press("ctrl+c")
	select {
	case msg := <-done:
		h.update(msg)
	case <-time.After(turnTimeout):
		t.Fatal("confirmation did not stop")
	}
	if h.m.busy || h.m.undoToken != "" || !strings.Contains(h.view(), report) {
		t.Fatal(h.view())
	}
}
