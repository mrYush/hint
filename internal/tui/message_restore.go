package tui

import (
	"context"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/mrYush/hint/internal/rpc"
)

type restorePreviewMsg struct {
	undoMsg
	from int
}

type restorePicker struct {
	result   rpc.UndoResult
	from     int
	selected []bool
	at       int
	vp       viewport.Model
}

func (m model) canRestore() bool {
	return !m.busy && m.recorded && m.sel >= 0 && m.sel < len(m.entries) && m.entries[m.sel].kind == entryUser && m.entries[m.sel].recordedTurn > 0
}

func (m model) requestRestore(req rpc.UndoRequest) (model, tea.Cmd) {
	ctx, cancel := context.WithCancel(m.ctx)
	m.busy, m.cancelTurn, m.undoToken = true, cancel, ""
	req.SessionID = m.sessionID
	m.status = "Checking file checkpoints…"
	if req.Confirm != "" {
		m.status = "Restoring selected files…"
	}
	return m, func() tea.Msg {
		defer cancel()
		result, err := m.cl.Undo(ctx, req)
		msg := undoMsg{sessionID: req.SessionID, result: result, err: err}
		if req.BeforeTurn > 0 {
			return restorePreviewMsg{msg, req.BeforeTurn}
		}
		msg.retryHint = "Preview the same message again in this session to check which files still need restoring."
		return msg
	}
}

func (m model) restorePreview(msg restorePreviewMsg) model {
	if msg.sessionID != m.sessionID {
		return m
	}
	m.busy, m.cancelTurn, m.status = false, nil, ""
	if msg.err != nil {
		m.status = msg.err.Error()
		return m
	}
	if len(msg.result.Files) == 0 || msg.result.Confirmation == "" {
		m.add(entry{kind: entryNotice, text: msg.result.Text, done: true})
		return m
	}
	p := &restorePicker{result: msg.result, from: msg.from, selected: make([]bool, len(msg.result.Files)), vp: viewport.New()}
	for i := range p.selected {
		p.selected[i] = true
	}
	p.layout(m.width, m.bodyHeight(), m.sty)
	m.restore = p
	return m
}

func (p *restorePicker) layout(w, h int, sty styles) {
	p.vp.SetWidth(max(w, 1))
	p.vp.SetHeight(max(h-2, 1))
	f := p.result.Files[p.at]
	p.vp.SetContent(wrap(p.result.Text, w) + "\n" + colorDiff(wrap(f.Detail, w), sty))
}

func (p *restorePicker) view(w, h int, sty styles) string {
	count := 0
	for _, v := range p.selected {
		if v {
			count++
		}
	}
	mark := "[ ]"
	if p.selected[p.at] {
		mark = "[x]"
	}
	title := fmt.Sprintf("Restore files to before turn %d · %d/%d selected", p.from, count, len(p.selected))
	file := fmt.Sprintf("%s %d/%d  %s", mark, p.at+1, len(p.selected), p.result.Files[p.at].Label)
	return lipgloss.NewStyle().MaxWidth(w).MaxHeight(h).Render(strings.Join([]string{sty.dialogTitle.Render(title), file, p.vp.View()}, "\n"))
}

func (m model) restoreKey(k tea.KeyPressMsg) (model, tea.Cmd) {
	p := m.restore
	at := p.at
	switch keyName(k) {
	case "up", "k":
		p.at = max(0, p.at-1)
	case "down", "j":
		p.at = min(len(p.selected)-1, p.at+1)
	case " ", "space":
		p.selected[p.at] = !p.selected[p.at]
	case "pgup":
		p.vp.ScrollUp(p.vp.Height())
	case "pgdown":
		p.vp.ScrollDown(p.vp.Height())
	case "esc", "q", "ctrl+c":
		m.restore = nil
	case "y", "Y":
		var ids []int
		for i, on := range p.selected {
			if on {
				ids = append(ids, p.result.Files[i].ID)
			}
		}
		if len(ids) == 0 {
			m.status = "Select at least one file with space, or press esc to cancel."
			return m, nil
		}
		m.restore = nil
		return m.requestRestore(rpc.UndoRequest{Confirm: p.result.Confirmation, Files: ids})
	}
	if p.at != at {
		p.layout(m.width, m.bodyHeight(), m.sty)
		p.vp.GotoTop()
	}
	return m, nil
}
