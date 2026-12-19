package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/cursor"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"

	"github.com/mrYush/hint/internal/config"
	"github.com/mrYush/hint/internal/rpc"
	"github.com/mrYush/hint/internal/shell"
	"github.com/mrYush/hint/pkg/agentapi"
)

// Layout, in lines: the header, the status line and the input box are
// fixed; the transcript takes the rest.
const (
	headerLines = 1
	statusLines = 1
	inputLines  = 3
)

const help = "enter sends · shift+enter newline · ↑↓ pgup/pgdn scroll · esc picks a message · tab completes · /help"

// model is the whole shell: the connection, the transcript and the three
// widgets. It is a value, as Bubble Tea wants; the pointers inside
// (dialog, picker, renderer) are the state that outlives one Update.
type model struct {
	hostShell  bool
	hostOnPick bool
	shellToken string
	undoToken  string
	restore    *restorePicker
	ctx        context.Context
	cl         *rpc.Client
	send       sender
	sessionID  string
	recorded   bool
	// ephemeral is the run's --no-session. /new repeats it.
	ephemeral     bool
	profile       rpc.ProfileRef
	serverVersion string
	dark          bool
	sty           styles

	width, height int
	vp            viewport.Model
	ta            textarea.Model
	spin          spinner.Model
	// md holds a markdown renderer per width in use.
	md map[int]*glamour.TermRenderer

	// entries is the transcript; rendered caches each entry's drawing at
	// the current width.
	entries  []entry
	rendered []string
	// turns counts the user turns so far; sel is the block the message
	// browser has selected, noSelection while the input has the focus.
	turns int
	sel   int

	// busy marks an operation using the current session; cancelTurn requests cancellation.
	busy        bool
	turnLimited bool
	cancelTurn  context.CancelFunc

	dialog *dialog
	picker *picker
	// profiles is the core's profile list, for Tab and the picker that
	// ppicker is while open.
	profiles []rpc.ProfileInfo
	ppicker  *profilePicker
	// setup is the configuration offer, setupForm the form while open.
	setup     *Setup
	setupForm *setupForm
	// comp is a Tab completion of a command in progress; cmpl is the
	// completion of a question by a model (WP1.6).
	comp *completion
	cmpl *completer
	// MCP server names are read without connecting; prompts load only for a
	// matching server prefix or an explicit prompt command.
	promptServers        []string
	promptServersLoaded  bool
	promptServersLoading bool
	prompts              []rpc.PromptInfo
	promptsLoaded        bool
	promptsLoading       bool
	promptValuesLoading  bool
	// mouse is the terminal's mouse reporting. Off, the terminal's own
	// selection works and copying text out of the transcript is a drag;
	// on, the wheel scrolls and a click copies the block under it.
	mouse bool
	// status is a one-line remark under the transcript until the next key.
	status string
	// quitArmed is a ctrl+c on an empty input; the next key decides
	// whether it was the first of two.
	quitArmed bool
	quitting  bool
}

func newModel(ctx context.Context, opts Options, dark bool, send sender) model {
	ta := textarea.New()
	ta.Placeholder = "ask hint"
	ta.Prompt = "› "
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.SetVirtualCursor(false)
	ta.SetHeight(inputLines)
	// Enter sends. A newline is shift+enter where the terminal can tell
	// it from enter (the kitty keyboard protocol, which Bubble Tea asks
	// for), alt+enter and ctrl+j everywhere, and a trailing backslash
	// before enter on any terminal at all — see newlineBeforeEnter.
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("shift+enter", "alt+enter", "ctrl+j"))
	ta.Focus()
	sty := newStyles(dark)
	// The input is set apart by the rule above it and its prompt, not by
	// a filled cursor line.
	tas := ta.Styles()
	tas.Focused.CursorLine = lipgloss.NewStyle()
	tas.Blurred.CursorLine = lipgloss.NewStyle()
	tas.Focused.Prompt = sty.you
	tas.Blurred.Prompt = sty.hint
	ta.SetStyles(tas)

	vp := viewport.New()
	// The transcript scrolls by page; the arrows belong to the input.
	for _, b := range []*key.Binding{&vp.KeyMap.Up, &vp.KeyMap.Down, &vp.KeyMap.Left, &vp.KeyMap.Right, &vp.KeyMap.HalfPageUp, &vp.KeyMap.HalfPageDown} {
		b.SetEnabled(false)
	}

	m := model{
		ctx:           ctx,
		cl:            opts.Client,
		hostShell:     opts.HostShell && opts.SessionID != "",
		hostOnPick:    opts.HostShell && opts.PickSession && opts.SessionID == "",
		send:          send,
		sessionID:     opts.SessionID,
		recorded:      opts.Recorded,
		ephemeral:     opts.Ephemeral,
		profile:       opts.Profile,
		serverVersion: opts.ServerVersion,
		setup:         opts.Setup,
		dark:          dark,
		sty:           sty,
		vp:            vp,
		ta:            ta,
		spin:          spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(sty.status)),
		entries:       fromHistory(opts.History, opts.TotalTurns, opts.Parent),
		sel:           noSelection,
		cmpl:          newCompleter(),
	}
	m.turns = turnsOf(m.entries)
	if opts.PickSession {
		m.picker = &picker{loading: true}
	}
	return m
}

func (m model) Init() tea.Cmd {
	cmds := []tea.Cmd{textarea.Blink, m.loadProfiles(), m.loadCompletionSettings()}
	if m.picker != nil {
		cl, ctx := m.cl, m.ctx
		cmds = append(cmds, func() tea.Msg {
			infos, err := cl.ListSessions(ctx)
			return sessionsMsg{infos: infos, err: err}
		})
	}
	return tea.Batch(cmds...)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
		return m, nil
	case tea.KeyPressMsg:
		return m.key(msg)
	case tea.MouseWheelMsg:
		if m.restore != nil {
			var cmd tea.Cmd
			m.restore.vp, cmd = m.restore.vp.Update(msg)
			return m, cmd
		}
		var cmd tea.Cmd
		m.vp, cmd = m.vp.Update(msg)
		return m, cmd
	case tea.MouseClickMsg:
		return m.click(tea.Mouse(msg))
	case spinner.TickMsg:
		if !m.busy {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case cursor.BlinkMsg:
		var cmd tea.Cmd
		m.ta, cmd = m.ta.Update(msg)
		return m, cmd

	case textDeltaMsg:
		m.appendText(string(msg))
		return m, nil
	case toolStartMsg:
		m.add(entry{kind: entryTool, name: msg.Name, text: shell.SummarizeArgs(msg.Arguments), done: true})
		return m, nil
	case toolEndMsg:
		switch {
		case msg.IsError:
			m.add(entry{kind: entryTool, name: msg.Name, text: shell.FirstLine(agentapi.ToolResult(msg).Text()), failed: true, done: true})
		case msg.Name == "todo":
			// The plan is for the user as much as for the model.
			m.add(entry{kind: entryNotice, text: agentapi.ToolResult(msg).Text(), done: true})
		}
		return m, nil
	case noticeMsg:
		m.add(entry{kind: entryNotice, text: string(msg), done: true})
		return m, nil
	case permissionMsg:
		m.dialog = newDialog(msg.req, msg.reply, m.width, m.bodyHeight(), m.sty)
		return m, nil
	case turnDoneMsg:
		m.finishTurn(msg)
		return m, nil

	case setupDoneMsg:
		return m.setupSaved(msg)
	case sessionsMsg:
		return m.sessionsLoaded(msg), nil
	case attachedMsg:
		m = m.attached(msg)
		if msg.err == nil && m.hostOnPick {
			m.hostOnPick = false
			return m.sandboxCommand("/sandbox host")
		}
		return m, nil
	case restorePreviewMsg:
		return m.restorePreview(msg), nil
	case undoMsg:
		if msg.sessionID == m.sessionID {
			m.cancelTurn = nil
			m.undoToken = msg.result.Confirmation
			m.busy = false
			m.status = ""
			if msg.err != nil {
				m.undoFailure(msg)
			} else {
				m.add(entry{kind: entryNotice, text: msg.result.Text, done: true})
			}
		}
		return m, nil
	case sandboxMsg:
		if m.sessionID == msg.session {
			m.busy = false
			m.shellToken = msg.status.Token
			if msg.err != nil {
				m.status = msg.err.Error()
			} else {
				m.hostShell = msg.status.Host
				m.status = ""
				m.add(entry{kind: entryNotice, text: msg.status.Text, done: true})
			}
		}
		return m, nil
	case reposMsg:
		return m.reposResult(msg)
	case profilesMsg:
		return m.profilesLoaded(msg), nil
	case profileMsg:
		return m.profileSwitched(msg), nil
	case completionSettingsMsg:
		return m.completionSettingsLoaded(msg), nil
	case completionMsg:
		return m.completed(msg), nil
	case idleTickMsg:
		return m.idleTick(msg)
	case warnTickMsg:
		return m.warnTick(msg), nil
	case modelsMsg:
		return m.modelsLoaded(msg), nil
	case promptServersMsg:
		return m.promptServersReady(msg)
	case promptListMsg:
		return m.promptListLoaded(msg)
	case promptCompletionMsg:
		return m.promptCompleted(msg), nil
	case promptExpansionMsg:
		return m.promptExpanded(msg)

	case tea.PasteMsg:
		// Bracketed paste: the terminal hands pasted text over as one
		// message, not as key presses, so it is not a question until the
		// user presses enter. A list or a dialog has nothing to paste into.
		if m.setupForm != nil {
			var cmd tea.Cmd
			fl := &m.setupForm.fields[m.setupForm.focus]
			fl.in, cmd = fl.in.Update(msg)
			return m, cmd
		}
		if m.restore != nil || m.picker != nil || m.ppicker != nil || m.dialog != nil {
			return m, nil
		}
		var cmd tea.Cmd
		m.ta, cmd = m.ta.Update(msg)
		var typed tea.Cmd
		m, typed = m.typed()
		return m, tea.Batch(cmd, typed)
	}
	// Whatever else arrives is for the input: the clipboard read behind
	// its ctrl+v comes back as a message of its own, for instance.
	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(msg)
	return m, cmd
}

// key routes a key press: to the list or the dialog while one is open,
// otherwise to the shell's own bindings and then to the input.
func (m model) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.status = ""
	k = usChord(k)
	// A second ctrl+c quits only if it is the very next key.
	if m.restore != nil {
		return m.restoreKey(k)
	}
	armed := m.quitArmed
	m.quitArmed = false
	if m.setupForm != nil {
		return m.setupKey(k)
	}
	if m.picker != nil {
		return m.pickerKey(k)
	}
	if m.ppicker != nil {
		return m.profileKey(k)
	}
	if m.dialog != nil {
		if m.dialog.key(k) {
			m.dialog = nil
		}
		return m, nil
	}
	if m.sel != noSelection {
		return m.browseKey(k)
	}
	if m.scrollKey(k) {
		return m, nil
	}
	// Any key but Tab withdraws a suggestion: it was for the text as it
	// stood, and Tab is the one way to take it.
	if k.String() != "tab" {
		m.cmpl.sugg = nil
	}
	switch k.String() {
	case "esc", "ctrl+up":
		// esc in an empty input, or ctrl+↑ from anywhere, hands the arrows
		// to the transcript's blocks.
		if (k.String() == "ctrl+up" || m.ta.Value() == "") && m.startBrowse() {
			return m, nil
		}
	case "ctrl+c":
		if m.busy {
			if m.cancelTurn != nil {
				m.cancelTurn()
				m.status = "stopping the current operation…"
			} else {
				m.status = "Waiting for the current operation to finish…"
			}
			return m, nil
		}
		// A line being typed is cleared first; on an empty input the
		// first press warns and the second leaves.
		if m.ta.Value() != "" {
			m.ta.Reset()
			m.comp = nil
			return m.typed()
		}
		if !armed {
			m.quitArmed = true
			m.status = "press ctrl+c again to exit (or ctrl+d)"
			return m, nil
		}
		return m.quit()
	case "ctrl+d":
		return m.quit()
	case "enter":
		if m.newlineBeforeEnter() {
			return m, nil
		}
		return m.submit()
	case "tab":
		return m.tab()
	case "ctrl+y":
		return m.copyLast()
	}
	before := m.ta.Value()
	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(k)
	if m.ta.Value() != before {
		var typed tea.Cmd
		m, typed = m.typed()
		cmd = tea.Batch(cmd, typed)
	}
	return m, cmd
}

// quit ends the shell; a running turn or prompt expansion is cancelled on the way out.
func (m model) quit() (model, tea.Cmd) {
	if m.busy && m.cancelTurn != nil {
		m.cancelTurn()
	}
	m.quitting = true
	return m, tea.Quit
}

// submit takes the input as a command or a question.
func (m model) submit() (model, tea.Cmd) {
	text := strings.TrimSpace(m.ta.Value())
	if text == "" {
		return m, nil
	}
	if strings.HasPrefix(text, "/") {
		m.ta.Reset()
		return m.runCommand(text)
	}
	return m.submitText(text)
}

// submitText sends a question or a user-invoked MCP prompt expansion.
func (m model) submitText(text string) (model, tea.Cmd) {
	if m.busy {
		m.status = "an answer is being written; Ctrl-C stops it"
		return m, nil
	}
	if m.sessionID == "" {
		m.status = "no session yet"
		return m, nil
	}
	m.ta.Reset()
	stop := m.cancelOnSubmit()
	m.undoToken = ""
	m.turnLimited = false
	m.add(entry{kind: entryUser, text: text, done: true})
	m.add(entry{kind: entryAssistant})
	m.busy = true
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelTurn = cancel
	go runTurn(ctx, m.cl, m.sessionID, text, m.send)
	return m, tea.Batch(m.spin.Tick, stop)
}

// finishTurn closes the streaming entry and renders it as markdown; a
// turn that produced nothing leaves no empty block behind.
func (m *model) finishTurn(msg turnDoneMsg) {
	for i := len(m.entries) - 1; i >= 0; i-- {
		if m.entries[i].kind == entryUser && m.entries[i].turn == m.turns {
			m.entries[i].recordedTurn = msg.res.RecordedTurn
			break
		}
	}
	m.busy = false
	if m.cancelTurn != nil {
		m.cancelTurn()
		m.cancelTurn = nil
	}
	m.dialog = nil
	if n := len(m.entries); n > 0 && m.entries[n-1].kind == entryAssistant && !m.entries[n-1].done {
		if m.entries[n-1].text == "" {
			m.entries = m.entries[:n-1]
			m.rendered = m.rendered[:n-1]
			// esc during the turn may have selected the removed block:
			// the selection moves to the block before it.
			if m.sel >= len(m.entries) {
				if len(m.entries) == 0 {
					m.endBrowse()
				} else {
					m.selectEntry(len(m.entries) - 1)
				}
			}
		} else {
			m.entries[n-1].done = true
			m.rendered[n-1] = m.draw(n - 1)
		}
	}
	switch {
	case errors.Is(msg.err, shell.ErrInterrupted):
		m.add(entry{kind: entryNotice, text: "interrupted", done: true})
	case msg.err != nil:
		text := shell.Explain(msg.err)
		if agentapi.KindOf(msg.err) == agentapi.ErrTurnLimit {
			m.turnLimited = true
			text += "\n" + shell.ContinueHint
		}
		var ae *agentapi.Error
		if m.setup != nil && errors.As(msg.err, &ae) && ae.Kind == agentapi.ErrAuth {
			text += "\n" + m.setup.Describe
			if m.setup.Save != nil {
				text += "\ntype /setup to fill the configuration in"
			}
		}
		m.add(entry{kind: entryNotice, text: text, done: true})
	default:
		m.setContent()
	}
}

// appendText grows the streaming answer, or starts one when the last
// entry is not an open answer.
func (m *model) appendText(delta string) {
	n := len(m.entries)
	if n == 0 || m.entries[n-1].kind != entryAssistant || m.entries[n-1].done {
		m.add(entry{kind: entryAssistant, text: delta})
		return
	}
	m.entries[n-1].text += delta
	m.rendered[n-1] = m.draw(n - 1)
	m.setContent()
}

// add appends an entry to the current turn and draws it; a question
// opens the next turn.
func (m *model) add(e entry) {
	if e.kind == entryUser {
		m.turns++
	}
	e.turn = m.turns
	m.entries = append(m.entries, e)
	m.rendered = append(m.rendered, m.draw(len(m.entries)-1))
	m.setContent()
}

// rerender redraws every entry, after a resize or a new history.
func (m *model) rerender() {
	m.rendered = make([]string, len(m.entries))
	for i := range m.entries {
		m.rendered[i] = m.draw(i)
	}
	m.setContent()
}

// setContent hands the transcript to the viewport and keeps the view at
// the bottom while the user has not scrolled away from it.
func (m *model) setContent() {
	follow := m.vp.AtBottom()
	m.vp.SetContent(strings.Join(m.rendered, "\n\n"))
	if follow {
		m.vp.GotoBottom()
	}
}

func (m *model) resize(w, h int) {
	m.width, m.height = w, h
	m.ta.SetWidth(w)
	m.vp.SetWidth(w)
	m.vp.SetHeight(m.bodyHeight())
	if m.restore != nil {
		m.restore.layout(w, m.bodyHeight(), m.sty)
	}
	m.md = nil // every renderer was for the old width
	m.rerender()
	if m.dialog != nil {
		m.dialog = newDialog(m.dialog.req, m.dialog.reply, w, m.bodyHeight(), m.sty)
	}
	if m.setupForm != nil {
		m.setupForm.setWidth(w)
	}
}

// bodyHeight is what the transcript, the dialog or the list may use.
func (m model) bodyHeight() int {
	return max(m.height-headerLines-statusLines-inputLines-1, 1)
}

func (m model) View() tea.View {
	if m.quitting || m.width == 0 {
		return tea.NewView("")
	}
	var body string
	switch {
	case m.restore != nil:
		body = m.restore.view(m.width, m.bodyHeight(), m.sty)
	case m.setupForm != nil:
		body = m.setupForm.view(m.setup.Describe, m.width, m.bodyHeight(), m.sty)
	case m.picker != nil:
		body = m.picker.view(m.width, m.bodyHeight(), m.sty)
	case m.ppicker != nil:
		body = m.ppicker.view(m.profile, m.width, m.bodyHeight(), m.sty)
	case m.dialog != nil:
		body = m.dialog.view(m.width, m.bodyHeight(), m.sty)
	default:
		body = m.vp.View()
	}
	content := strings.Join([]string{m.header(), body, m.statusLine(), m.ta.View()}, "\n")
	v := tea.NewView(content)
	v.AltScreen = true
	// Ask for the US key behind a press (BaseCode), so that one-letter
	// commands work in any layout where the terminal can tell.
	v.KeyboardEnhancements.ReportAlternateKeys = true
	if m.mouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	if m.picker == nil && m.ppicker == nil && m.dialog == nil && m.setupForm == nil && m.restore == nil && m.sel == noSelection {
		if c := m.ta.Cursor(); c != nil {
			c.Y += headerLines + m.bodyHeight() + statusLines
			v.Cursor = c
		}
	}
	return v
}

func (m model) header() string {
	session := "no session"
	if m.sessionID != "" {
		session = "session " + short(m.sessionID)
		if !m.recorded {
			session += " (not recorded)"
		}
	}
	meta := " · " + session
	if m.hostShell {
		meta = " · HOST" + meta
	}
	if m.profile.Profile != "" {
		meta += " · " + describeProfile(m.profile)
	}
	if m.serverVersion != "" {
		meta += " · core " + m.serverVersion
	}
	// Scrolled away from the end, the header says how far.
	if n := m.below(); n > 0 && m.picker == nil && m.ppicker == nil && m.dialog == nil && m.setupForm == nil && m.restore == nil {
		meta += fmt.Sprintf(" · ↓ %d more lines, ctrl+end", n)
	}
	return rule(m.sty.header.Render("hint")+m.sty.hint.Render(meta), m.width, m.sty)
}

// statusLine is the rule between the transcript and the input, carrying
// what the user should know right now.
func (m model) statusLine() string {
	var text string
	switch {
	case m.status != "":
		text = m.sty.status.Render(m.status)
	case m.restore != nil:
		text = m.sty.hint.Render("↑↓ file · space select · pgup/pgdn diff · y restore selected · esc cancel")
	case m.canRestore():
		text = m.sty.hint.Render(fmt.Sprintf("turn %d · r restore files to before this message · ↑↓ move · y copy · f fork", m.entries[m.sel].recordedTurn))
	case m.sel != noSelection:
		text = m.sty.hint.Render(fmt.Sprintf("turn %d · ↑↓ move · y copy · f fork · g/G first/last · esc back to the input", m.entries[m.sel].turn))
	case m.busy:
		text = m.spin.View() + m.sty.status.Render(" thinking… ctrl+c stops")
	case m.suggestionLine() != "":
		text = m.sty.hint.Render(m.suggestionLine())
	default:
		text = m.sty.hint.Render(help)
	}
	return rule(text, m.width, m.sty)
}

// runCommand executes a slash command from the table.
func (m model) runCommand(line string) (model, tea.Cmd) {
	fields, err := shell.SplitWords(line)
	if err != nil {
		m.status = "invalid command: " + err.Error()
		return m, nil
	}
	if len(fields) == 0 {
		return m, nil
	}
	name, arg := fields[0], ""
	if len(fields) > 1 {
		arg = fields[1]
	}
	if name == "/quit" {
		name = "/exit"
	}
	promptServer, promptName, isPrompt := rpc.ParsePromptCommand(name)
	known := isPrompt
	for _, c := range commands() {
		known = known || c.name == name
	}
	enabled := isPrompt && !m.busy && m.sessionID != ""
	if m.busy && m.sessionID != "" && name == "/repos" && len(fields) == 2 && arg == "index" {
		enabled = true
	}
	for _, c := range m.available() {
		enabled = enabled || c.name == name
	}
	switch {
	case !known:
		m.status = fmt.Sprintf("unknown command %s; /help lists them", name)
		return m, nil
	case !enabled:
		m.status = name + " is not available right now"
		return m, nil
	case isPrompt:
		return m.expandPrompt(promptServer, promptName, fields[1:])
	}
	switch name {
	case "/goon":
		if len(fields) != 1 {
			m.status = "/goon takes no argument"
			return m, nil
		}
		return m.submitText(shell.ContinuePrompt)
	case "/config":
		return m.configCommand(fields[1:])
	case "/exit":
		return m.quit()
	case "/help":
		m.add(entry{kind: entryNotice, text: helpText(), done: true})
	case "/sessions":
		return m.openPicker()
	case "/new":
		if len(fields) > 1 {
			m.status = "/new takes no argument"
			return m, nil
		}
		return m.openFresh()
	case "/prompts":
		return m.loadPrompts(true, "")
	case "/completion":
		return m.completionCommand(arg)
	case "/undo":
		return m.undoCommand(fields[1:])
	case "/sandbox":
		return m.sandboxCommand(line)
	case "/repos":
		return m.reposCommand(fields[1:])
	case "/profile":
		if arg == "" {
			return m.openProfiles()
		}
		ref := rpc.ProfileRef{Profile: arg}
		if len(fields) > 2 {
			ref.Model = fields[2]
		}
		return m.switchProfile(ref)
	case "/setup":
		return m.openSetup()
	case "/mouse":
		m.mouse = !m.mouse
		if m.mouse {
			m.status = "mouse on: the wheel scrolls, a click copies a block; /mouse again to select text with the terminal"
		} else {
			m.status = "mouse off: select text with the terminal; ctrl+y or /copy copies the last answer"
		}
	case "/copy":
		text, ok := m.copyTarget(arg)
		if !ok {
			m.status = "nothing to copy for " + strings.TrimSpace("/copy "+arg)
			return m, nil
		}
		m.status = copied(copyLabel(arg), text)
		return m, copyCmd(text)
	}
	return m, nil
}

func copyLabel(arg string) string {
	if arg == "" {
		return "answer"
	}
	return arg
}

// copyLast is ctrl+y: the last answer, without typing a command.
func (m model) copyLast() (model, tea.Cmd) {
	text, ok := m.copyTarget("answer")
	if !ok {
		m.status = "no answer to copy yet"
		return m, nil
	}
	m.status = copied("answer", text)
	return m, copyCmd(text)
}

// click copies the transcript block under the pointer; it only arrives
// while mouse mode is on.
func (m model) click(mouse tea.Mouse) (model, tea.Cmd) {
	if m.restore != nil || mouse.Button != tea.MouseLeft || m.picker != nil || m.ppicker != nil || m.dialog != nil {
		return m, nil
	}
	i := m.entryAt(mouse.Y)
	if i < 0 || m.entries[i].text == "" {
		return m, nil
	}
	m.status = copied("block", m.entries[i].text)
	return m, copyCmd(m.entries[i].text)
}

// configCommand runs /config: show and keys print, set and unset change a
// file. The answer, or why there is none, goes to the transcript.
func (m model) configCommand(args []string) (model, tea.Cmd) {
	sub := "show"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	project := len(args) > 0 && args[0] == "--project"
	if project {
		args = args[1:]
	}
	var text string
	var err error
	switch {
	case sub == "show":
		text, err = m.setup.Show()
	case sub == "keys":
		text = configKeysHelp()
	case sub == "set" && len(args) >= 2:
		if k, _, lerr := config.LookupKey(args[0]); lerr == nil && k.Type == config.TypeSecret {
			err = errors.New("a key typed here stays in the input line in plain sight: use /setup, which masks it")
			break
		}
		text, err = m.setup.Set(args[0], strings.Join(args[1:], " "), project)
	case sub == "unset" && len(args) == 1:
		text, err = m.setup.Unset(args[0], project)
	default:
		m.status = "usage: /config show | keys | set [--project] <key> <value> | unset [--project] <key>"
		return m, nil
	}
	if err != nil {
		m.status = err.Error()
		return m, nil
	}
	m.add(entry{kind: entryNotice, text: text, done: true})
	return m, nil
}

// configKeysHelp is /config keys: every key with its type hint and help.
func configKeysHelp() string {
	var b strings.Builder
	for _, k := range config.Keys() {
		fmt.Fprintf(&b, "%s — %s", strings.Replace(k.Path, "*", "<profile>", 1), k.Help)
		switch {
		case len(k.Enum) > 0:
			fmt.Fprintf(&b, " (%s)", strings.Join(k.Enum, " | "))
		case k.Default != "":
			fmt.Fprintf(&b, " (default %s)", k.Default)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// newlineBeforeEnter turns a backslash right before the cursor into a
// newline, the way a shell continues a line. It is the one newline that
// works on every terminal: shift+enter needs a terminal that reports it,
// and an editor's terminal may keep alt+enter for itself.
func (m *model) newlineBeforeEnter() bool {
	v := m.ta.Value()
	if !strings.HasSuffix(v, "\\") || m.ta.Line() != m.ta.LineCount()-1 {
		return false
	}
	m.ta.SetValue(strings.TrimSuffix(v, "\\") + "\n")
	return true
}
