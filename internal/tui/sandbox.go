package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/mrYush/hint/internal/rpc"
	"github.com/mrYush/hint/internal/shell"
)

type sandboxMsg struct {
	session string
	status  rpc.SandboxStatus
	err     error
}

func (m model) sandboxCommand(line string) (model, tea.Cmd) {
	m.busy = true
	return m, func() tea.Msg {
		status, err := shell.Sandbox(m.ctx, m.cl, m.sessionID, line, m.shellToken)
		return sandboxMsg{m.sessionID, status, err}
	}
}
