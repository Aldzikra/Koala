package tui

import (
	"slices"
	"strings"
)

// --- completion ---------------------------------------------------------

func lastWord(value string) string {
	return value[strings.LastIndexAny(value, " \n")+1:]
}

func (m *model) refreshMenu() {
	m.menu.items, m.menu.cursor = nil, 0
	if m.menu.closed {
		return
	}
	value := m.input.Value()
	if strings.HasPrefix(value, "/") {
		for _, command := range commands {
			if strings.HasPrefix(command.value, value) {
				m.menu.items = append(m.menu.items, command)
			}
		}
		return
	}
	query, ok := strings.CutPrefix(lastWord(value), "@")
	if !ok {
		return
	}
	if slices.Contains(m.menu.files, query) {
		return
	}
	m.menu.items = m.matchFiles(query)
}

// complete handles tab when no menu is open: an empty input takes the
// suggestion, and a partial command or path is completed or offered as a menu.
func (m *model) complete() {
	value := m.input.Value()
	if strings.TrimSpace(value) == "" {
		m.SetInput(suggestion)
		return
	}
	m.menu.closed = false
	m.refreshMenu()
	word := lastWord(value)
	if len(m.menu.items) == 0 && word != "" && !strings.HasPrefix(word, "@") && !strings.HasPrefix(value, "/") {
		m.menu.items = m.matchFiles(word)
	}
	switch len(m.menu.items) {
	case 0:
		m.editor.hint = "nothing to complete · @ for files, / for commands"
	case 1:
		m.acceptMenu()
	}
}

// matchFiles lists files containing query, those starting with it first.
func (m *model) matchFiles(query string) []menuItem {
	query = strings.ToLower(query)
	var prefixed, others []menuItem
	for _, file := range m.menu.files {
		lower := strings.ToLower(file)
		base := lower[strings.LastIndex(lower, "/")+1:]
		switch {
		case strings.HasPrefix(lower, query), strings.HasPrefix(base, query):
			prefixed = append(prefixed, menuItem{value: file})
		case strings.Contains(lower, query):
			others = append(others, menuItem{value: file})
		}
	}
	items := append(prefixed, others...)
	return items[:min(len(items), maxMenuRows)]
}

func (m *model) acceptMenu() {
	item := m.menu.items[m.menu.cursor]
	value := m.input.Value()
	m.pushUndo(value)
	if strings.HasPrefix(value, "/") {
		m.SetInput(item.value + " ")
	} else {
		m.SetInput(strings.TrimSuffix(value, lastWord(value)) + "@" + item.value + " ")
	}
	m.menu.items = nil
}
