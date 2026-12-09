package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// --- history ------------------------------------------------------------

func (m *model) Remember(text string) {
	if n := len(m.editor.history); n == 0 || m.editor.history[n-1] != text {
		m.editor.history = append(m.editor.history, text)
	}
	m.editor.historyIndex = len(m.editor.history)
}

func (m *model) recall(step int) {
	next := m.editor.historyIndex + step
	if next < 0 || next > len(m.editor.history) {
		return
	}
	if m.editor.historyIndex == len(m.editor.history) {
		m.editor.draft = m.input.Value()
	}
	m.editor.historyIndex = next
	if next == len(m.editor.history) {
		m.SetInput(m.editor.draft)
	} else {
		m.SetInput(m.editor.history[next])
	}
	// A recalled command must not hijack the next arrow key.
	m.menu.items, m.menu.closed = nil, true
}

func (m *model) searchMatch() (string, bool) {
	skip := m.search.skip
	for i := len(m.editor.history) - 1; i >= 0; i-- {
		if strings.Contains(strings.ToLower(m.editor.history[i]), strings.ToLower(m.search.query)) {
			if skip == 0 {
				return m.editor.history[i], true
			}
			skip--
		}
	}
	return "", false
}

func (m *model) searchKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "ctrl+c", "ctrl+g":
		m.search.active = false
		m.SetInput(m.editor.draft)
		return nil
	case "enter", "tab", "right":
		m.search.active = false
		return nil
	case "ctrl+r":
		m.search.skip++
		if _, ok := m.searchMatch(); !ok {
			m.search.skip--
		}
	case "backspace":
		if runes := []rune(m.search.query); len(runes) > 0 {
			m.search.query = string(runes[:len(runes)-1])
		}
		m.search.skip = 0
	default:
		if msg.Type != tea.KeyRunes && msg.Type != tea.KeySpace {
			return nil
		}
		m.search.query += string(msg.Runes)
		m.search.skip = 0
	}
	if match, ok := m.searchMatch(); ok && m.search.query != "" {
		m.SetInput(match)
		m.menu.items = nil
	}
	return nil
}

// --- completion ---------------------------------------------------------
