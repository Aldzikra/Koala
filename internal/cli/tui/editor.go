package tui

import (
	tea "github.com/charmbracelet/bubbletea"
)

func (m *model) edit(msg tea.KeyMsg) tea.Cmd {
	before := m.input.Value()
	// Full height first: the text area otherwise keeps a stale scroll offset.
	m.input.SetHeight(maxInputRows)
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.fitInput()

	after := m.input.Value()
	if before == after {
		return cmd
	}
	m.pushUndo(before)
	switch msg.String() {
	case "ctrl+u", "ctrl+k", "ctrl+w", "alt+backspace", "alt+d":
		m.editor.killed = removed(before, after)
	}
	m.menu.closed = false
	m.editor.historyIndex = len(m.editor.history)
	m.refreshMenu()
	return cmd
}

// removed returns the text deleted between two versions of the input.
func removed(before, after string) string {
	b, a := []rune(before), []rune(after)
	start := 0
	for start < len(a) && a[start] == b[start] {
		start++
	}
	return string(b[start : start+len(b)-len(a)])
}

func (m *model) pushUndo(value string) {
	m.editor.undo = append(m.editor.undo, value)
	if len(m.editor.undo) > maxUndo {
		m.editor.undo = m.editor.undo[1:]
	}
}
