package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"
	"github.com/mrYush/hint/internal/rpc"
	"github.com/mrYush/hint/internal/shell"
)

type undoMsg struct {
	sessionID string
	result    rpc.UndoResult
	err       error
	retryHint string
}

// undoFailure keeps recovery instructions in the transcript when a confirmation fails.
func (m *model) undoFailure(msg undoMsg) {
	if msg.retryHint == "" {
		m.status = msg.err.Error()
		return
	}
	m.add(entry{kind: entryNotice, text: msg.err.Error() + "\n" + msg.retryHint, done: true})
}

func (m model) undoCommand(args []string) (model, tea.Cmd) {
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelTurn = cancel
	m.busy = true
	m.status = "Checking file checkpoint…"
	return m, func() tea.Msg {
		defer cancel()
		result, err := shell.Undo(ctx, m.cl, m.sessionID, args, m.undoToken)
		msg := undoMsg{sessionID: m.sessionID, result: result, err: err}
		if len(args) == 1 && args[0] == "confirm" && m.undoToken != "" {
			msg.retryHint = "Preview the same turn again in this session to check which files still need restoring."
		}
		return msg
	}
}
