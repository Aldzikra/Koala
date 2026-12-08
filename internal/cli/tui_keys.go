package cli

import (
	"slices"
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
	{"/readme", "generate README.md (optional: template)"},
	{"/model", "choose the model"},
	{"/provider", "switch AI provider"},
	{"/auth", "connect a provider or replace an API key"},
	{"/permissions", "show what is allowed (reset: ask again)"},
	{"/copy", "copy the last answer to the clipboard"},
	{"/clear", "archive this conversation and start fresh"},
	{"/exit", "leave"},
}

func (m *model) handleKey(msg tea.KeyMsg) tea.Cmd {
	m.editor.hint = ""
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
	if m.split.enabled {
		switch k {
		case "ctrl+b":
			m.split.sidebar = !m.split.sidebar
			m.syncViewport()
			return nil
		case "pgup":
			m.scrollPage(-1)
			return nil
		case "pgdown":
			m.scrollPage(1)
			return nil
		case "ctrl+up":
			m.scrollLine(-1)
			return nil
		case "ctrl+down":
			m.scrollLine(1)
			return nil
		case "end":
			m.scrollEnd()
			return nil
		}
	}
	if k != "ctrl+c" && k != "ctrl+d" {
		m.editor.lastQuit = time.Time{}
	}
	if k != "esc" {
		m.editor.lastEsc = time.Time{}
	}

	if len(m.menu.items) > 0 {
		switch k {
		case "up", "ctrl+p":
			m.menu.cursor = (m.menu.cursor + len(m.menu.items) - 1) % len(m.menu.items)
			return nil
		case "down", "ctrl+n":
			m.menu.cursor = (m.menu.cursor + 1) % len(m.menu.items)
			return nil
		case "tab":
			m.acceptMenu()
			return nil
		case "enter":
			isCommand := strings.HasPrefix(value, "/")
			m.acceptMenu()
			if isCommand {
				return m.send()
			}
			return nil
		case "esc":
			m.menu.items, m.menu.closed = nil, true
			return nil
		}
	}

	switch k {
	case "enter":
		// "\" + enter is a newline in terminals that cannot send shift+enter.
		if strings.HasSuffix(value, `\`) {
			m.pushUndo(value)
			m.SetInput(strings.TrimSuffix(value, `\`) + "\n")
			return nil
		}
		return m.send()
	case "ctrl+c":
		switch {
		case m.working():
			m.interrupt()
			return nil
		case value != "":
			m.pushUndo(value)
			m.SetInput("")
			return nil
		}
		return m.quitTwice("ctrl+c")
	case "ctrl+d":
		if value == "" {
			return m.quitTwice("ctrl+d")
		}
	case "esc":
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
				return nil
			}
			m.editor.lastEsc = time.Now()
			m.editor.hint = "esc again to clear"
		}
		return nil
	case "tab":
		m.complete()
		return nil
	case "shift+tab":
		m.cycleMode()
		return nil
	case "ctrl+l":
		return tea.ClearScreen
	case "ctrl+z":
		return tea.Suspend
	case "ctrl+r":
		m.search.active, m.search.query, m.search.skip = true, "", 0
		m.editor.draft = value
		return nil
	case "ctrl+o":
		if m.turn.lastOutput != "" {
			m.emit(renderFullOutput(m.turn.lastOutput))
		}
		return nil
	case "ctrl+_":
		if n := len(m.editor.undo); n > 0 {
			previous := m.editor.undo[n-1]
			m.editor.undo = m.editor.undo[:n-1]
			m.SetInput(previous)
		}
		return nil
	case "ctrl+y":
		if m.editor.killed != "" {
			m.pushUndo(value)
			m.input.SetHeight(maxInputRows)
			m.input.InsertString(m.editor.killed)
			m.fitInput()
			m.refreshMenu()
		}
		return nil
	case "?":
		if value == "" {
			m.menu.showHelp = !m.menu.showHelp
			return nil
		}
	case "up", "ctrl+p":
		if m.input.Line() == 0 && m.input.LineInfo().RowOffset == 0 {
			m.recall(-1)
			return nil
		}
	case "down", "ctrl+n":
		info := m.input.LineInfo()
		if m.input.Line() == m.input.LineCount()-1 && info.RowOffset >= info.Height-1 {
			m.recall(1)
			return nil
		}
	}
	m.menu.showHelp = false
	return m.edit(msg)
}

// edit passes a key to the text area, recording undo and killed text.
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
