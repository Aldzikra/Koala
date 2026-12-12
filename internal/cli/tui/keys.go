package tui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type menuItem struct{ value, help string }

var commands = []menuItem{
	{"/help", "commands and shortcuts"},
	{"/commit", "commit staged changes (optional: message)"},
	{"/push", "push the current branch"},
	{"/pull", "pull the current branch"},
	{"/reset", "reset the branch safely (soft, mixed, hard, keep)"},
	{"/readme", "generate README.md (optional: template)"},
	{"/refactor", "inspect, plan, edit in small steps, then run checks"},
	{"/docs", "scan documentation gaps, then write docs"},
	{"/pr", "show or open the pull request for this branch"},
	{"/resolve", "resolve merge or rebase conflicts (optional: path)"},
	{"/review", "review a pull request (default: this branch's)"},
	{"/cleanup", "delete merged branches (branch or --all)"},
	{"/checks", "summarize the latest workflow runs"},
	{"/ci", "scan then generate GitHub Actions workflows"},
	{"/model", "choose the model"},
	{"/provider", "switch AI provider"},
	{"/auth", "connect a provider or replace an API key"},
	{"/security", "scan for leaked secrets and offer fixes"},
	{"/undo", "undo Koala's last action (list or <id>)"},
	{"/redo", "redo the last undo"},
	{"/permissions", "show what is allowed (reset: ask again)"},
	{"/copy", "copy the last answer to the clipboard"},
	{"/clear", "archive this conversation and start fresh"},
	{"/exit", "leave"},
}

func (m *model) handleKey(msg tea.KeyMsg) tea.Cmd {
	m.editor.hint = ""
	if m.pager.active {
		return m.pagerKey(msg)
	}
	if m.dialog != nil {
		return m.dialogKey(msg)
	}
	if m.search.active {
		return m.searchKey(msg)
	}
	if msg.Paste {
		return m.edit(msg)
	}

	value := m.input.Value()
	k := msg.String()
	if cmd, handled := m.handleRollbackKey(k, value); handled {
		return cmd
	}
	if cmd, handled := m.handleSplitKey(k); handled {
		return cmd
	}
	if k != "ctrl+c" && k != "ctrl+d" {
		m.editor.lastQuit = time.Time{}
	}
	if k != "esc" {
		m.editor.lastEsc = time.Time{}
	}
	if cmd, handled := m.handleMenuKey(k, value); handled {
		return cmd
	}
	if cmd, handled := m.handleShortcutKey(k, value); handled {
		return cmd
	}
	m.menu.showHelp = false
	return m.edit(msg)
}

// handleSplitKey owns the keys that only exist on the alternate screen.
func (m *model) handleSplitKey(k string) (tea.Cmd, bool) {
	if !m.split.enabled {
		return nil, false
	}
	switch k {
	case "ctrl+b":
		m.split.sidebar = !m.split.sidebar
		m.syncViewport()
	case "pgup":
		m.scrollPage(-1)
	case "pgdown":
		m.scrollPage(1)
	case "ctrl+up":
		m.scrollLine(-1)
	case "ctrl+down":
		m.scrollLine(1)
	case "end":
		m.scrollEnd()
	default:
		return nil, false
	}
	return nil, true
}

// handleMenuKey drives the completion menu while it is open.
func (m *model) handleMenuKey(k, value string) (tea.Cmd, bool) {
	if len(m.menu.items) == 0 {
		return nil, false
	}
	switch k {
	case "up", "ctrl+p":
		m.menu.cursor = (m.menu.cursor + len(m.menu.items) - 1) % len(m.menu.items)
	case "down", "ctrl+n":
		m.menu.cursor = (m.menu.cursor + 1) % len(m.menu.items)
	case "tab":
		m.acceptMenu()
	case "enter":
		isCommand := strings.HasPrefix(value, "/")
		m.acceptMenu()
		if isCommand {
			return m.send(), true
		}
	case "esc":
		m.menu.items, m.menu.closed = nil, true
	default:
		return nil, false
	}
	return nil, true
}

// handleShortcutKey dispatches the editing and navigation keys. It reports
// false when the key belongs to the text area instead.
func (m *model) handleShortcutKey(k, value string) (tea.Cmd, bool) {
	if cmd, ok := m.handleEditKey(k, value); ok {
		return cmd, true
	}
	if cmd, ok := m.handleViewKey(k, value); ok {
		return cmd, true
	}
	if cmd, ok := m.handleNavKey(k); ok {
		return cmd, true
	}
	return nil, false
}

func (m *model) handleEditKey(k, value string) (tea.Cmd, bool) {
	switch k {
	case "enter":
		// "\" + enter is a newline in terminals that cannot send shift+enter.
		if strings.HasSuffix(value, `\`) {
			m.pushUndo(value)
			m.SetInput(strings.TrimSuffix(value, `\`) + "\n")
			return nil, true
		}
		return m.send(), true
	case "ctrl+c":
		return m.handleInterruptKey(value), true
	case "ctrl+d":
		if value == "" {
			return m.quitTwice("ctrl+d"), true
		}
		return nil, false
	case "esc":
		m.handleEscapeKey(value)
		return nil, true
	case "tab":
		m.complete()
		return nil, true
	case "shift+tab":
		m.cycleMode()
		return nil, true
	}
	return nil, false
}

func (m *model) handleViewKey(k, value string) (tea.Cmd, bool) {
	switch k {
	case "ctrl+l":
		return tea.ClearScreen, true
	case "ctrl+z":
		return tea.Suspend, true
	case "ctrl+r":
		m.search.active, m.search.query, m.search.skip = true, "", 0
		m.editor.draft = value
		return nil, true
	case "ctrl+o":
		if m.turn.lastOutput != "" {
			m.emit(renderFullOutput(m.turn.lastOutput))
		}
		return nil, true
	case "ctrl+_":
		m.undo()
		return nil, true
	case "ctrl+y":
		m.yank()
		return nil, true
	case "?":
		if value == "" {
			m.menu.showHelp = !m.menu.showHelp
			return nil, true
		}
	}
	return nil, false
}

func (m *model) handleNavKey(k string) (tea.Cmd, bool) {
	switch k {
	case "up", "ctrl+p", "down", "ctrl+n":
		return m.handleHistoryKey(k)
	}
	return nil, false
}

// handleHistoryKey recalls earlier input when the cursor is at the edge, so
// multiline editing keeps the arrow keys.
func (m *model) handleHistoryKey(k string) (tea.Cmd, bool) {
	switch k {
	case "up", "ctrl+p":
		if m.input.Line() == 0 && m.input.LineInfo().RowOffset == 0 {
			m.recall(-1)
			return nil, true
		}
	case "down", "ctrl+n":
		info := m.input.LineInfo()
		if m.input.Line() == m.input.LineCount()-1 && info.RowOffset >= info.Height-1 {
			m.recall(1)
			return nil, true
		}
	}
	return nil, false
}

func (m *model) handleInterruptKey(value string) tea.Cmd {
	switch {
	case m.working():
		m.interrupt()
	case value != "":
		m.pushUndo(value)
		m.SetInput("")
	default:
		return m.quitTwice("ctrl+c")
	}
	return nil
}

func (m *model) handleEscapeKey(value string) {
	switch {
	case m.menu.showHelp:
		m.menu.showHelp = false
	case m.working():
		m.interrupt()
	case value != "":
		if time.Since(m.editor.lastEsc) < confirmAgain {
			m.pushUndo(value)
			m.Remember(value)
			m.SetInput("")
			m.editor.lastEsc = time.Time{}
			return
		}
		m.editor.lastEsc = time.Now()
		m.editor.hint = "esc again to clear"
	}
}

func (m *model) undo() {
	if n := len(m.editor.undo); n > 0 {
		previous := m.editor.undo[n-1]
		m.editor.undo = m.editor.undo[:n-1]
		m.SetInput(previous)
	}
}

func (m *model) yank() {
	if m.editor.killed == "" {
		return
	}
	m.pushUndo(m.input.Value())
	m.input.SetHeight(maxInputRows)
	m.input.InsertString(m.editor.killed)
	m.fitInput()
	m.refreshMenu()
}

// edit passes a key to the text area, recording undo and killed text.

func (m *model) send() tea.Cmd {
	value := strings.TrimSpace(m.input.Value())
	if value == "" {
		return nil
	}
	m.Remember(value)
	m.editor.undo = nil
	m.menu.showHelp = false
	m.SetInput("")
	return m.submit(value)
}

func (m *model) quitTwice(name string) tea.Cmd {
	if time.Since(m.editor.lastQuit) < confirmAgain {
		return tea.Quit
	}
	m.editor.lastQuit = time.Now()
	m.editor.hint = "press " + name + " again to exit"
	return nil
}
