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
	m.hint = ""
	if m.dialog != nil {
		return m.dialogKey(msg)
	}
	if m.searching {
		return m.searchKey(msg)
	}
	if msg.Paste {
		return m.edit(msg)
	}

	value := m.input.Value()
	k := msg.String()
	if m.split {
		switch k {
		case "ctrl+b":
			m.sidebar = !m.sidebar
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
		m.lastQuit = time.Time{}
	}
	if k != "esc" {
		m.lastEsc = time.Time{}
	}

	if len(m.menu) > 0 {
		switch k {
		case "up", "ctrl+p":
			m.menuCursor = (m.menuCursor + len(m.menu) - 1) % len(m.menu)
			return nil
		case "down", "ctrl+n":
			m.menuCursor = (m.menuCursor + 1) % len(m.menu)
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
			m.menu, m.menuClosed = nil, true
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
		case m.showHelp:
			m.showHelp = false
		case m.working():
			m.interrupt()
		case value != "":
			if time.Since(m.lastEsc) < confirmAgain {
				m.pushUndo(value)
				m.Remember(value)
				m.SetInput("")
				m.lastEsc = time.Time{}
				return nil
			}
			m.lastEsc = time.Now()
			m.hint = "esc again to clear"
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
		m.searching, m.query, m.searchSkip = true, "", 0
		m.draft = value
		return nil
	case "ctrl+o":
		if m.lastOutput != "" {
			m.emit(renderFullOutput(m.lastOutput))
		}
		return nil
	case "ctrl+_":
		if n := len(m.undo); n > 0 {
			previous := m.undo[n-1]
			m.undo = m.undo[:n-1]
			m.SetInput(previous)
		}
		return nil
	case "ctrl+y":
		if m.killed != "" {
			m.pushUndo(value)
			m.input.SetHeight(maxInputRows)
			m.input.InsertString(m.killed)
			m.fitInput()
			m.refreshMenu()
		}
		return nil
	case "?":
		if value == "" {
			m.showHelp = !m.showHelp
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
	m.showHelp = false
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
		m.killed = removed(before, after)
	}
	m.menuClosed = false
	m.historyIndex = len(m.history)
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
	m.undo = append(m.undo, value)
	if len(m.undo) > maxUndo {
		m.undo = m.undo[1:]
	}
}

func (m *model) send() tea.Cmd {
	value := strings.TrimSpace(m.input.Value())
	if value == "" {
		return nil
	}
	m.Remember(value)
	m.undo = nil
	m.showHelp = false
	m.SetInput("")
	return m.submit(value)
}

func (m *model) quitTwice(name string) tea.Cmd {
	if time.Since(m.lastQuit) < confirmAgain {
		return tea.Quit
	}
	m.lastQuit = time.Now()
	m.hint = "press " + name + " again to exit"
	return nil
}

// --- history ------------------------------------------------------------

func (m *model) Remember(text string) {
	if n := len(m.history); n == 0 || m.history[n-1] != text {
		m.history = append(m.history, text)
	}
	m.historyIndex = len(m.history)
}

func (m *model) recall(step int) {
	next := m.historyIndex + step
	if next < 0 || next > len(m.history) {
		return
	}
	if m.historyIndex == len(m.history) {
		m.draft = m.input.Value()
	}
	m.historyIndex = next
	if next == len(m.history) {
		m.SetInput(m.draft)
	} else {
		m.SetInput(m.history[next])
	}
	// A recalled command must not hijack the next arrow key.
	m.menu, m.menuClosed = nil, true
}

func (m *model) searchMatch() (string, bool) {
	skip := m.searchSkip
	for i := len(m.history) - 1; i >= 0; i-- {
		if strings.Contains(strings.ToLower(m.history[i]), strings.ToLower(m.query)) {
			if skip == 0 {
				return m.history[i], true
			}
			skip--
		}
	}
	return "", false
}

func (m *model) searchKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "ctrl+c", "ctrl+g":
		m.searching = false
		m.SetInput(m.draft)
		return nil
	case "enter", "tab", "right":
		m.searching = false
		return nil
	case "ctrl+r":
		m.searchSkip++
		if _, ok := m.searchMatch(); !ok {
			m.searchSkip--
		}
	case "backspace":
		if runes := []rune(m.query); len(runes) > 0 {
			m.query = string(runes[:len(runes)-1])
		}
		m.searchSkip = 0
	default:
		if msg.Type != tea.KeyRunes && msg.Type != tea.KeySpace {
			return nil
		}
		m.query += string(msg.Runes)
		m.searchSkip = 0
	}
	if match, ok := m.searchMatch(); ok && m.query != "" {
		m.SetInput(match)
		m.menu = nil
	}
	return nil
}

// --- completion ---------------------------------------------------------

func lastWord(value string) string {
	return value[strings.LastIndexAny(value, " \n")+1:]
}

func (m *model) refreshMenu() {
	m.menu, m.menuCursor = nil, 0
	if m.menuClosed {
		return
	}
	value := m.input.Value()
	if strings.HasPrefix(value, "/") {
		for _, command := range commands {
			if strings.HasPrefix(command.value, value) {
				m.menu = append(m.menu, command)
			}
		}
		return
	}
	query, ok := strings.CutPrefix(lastWord(value), "@")
	if !ok {
		return
	}
	if slices.Contains(m.files, query) {
		return
	}
	m.menu = m.matchFiles(query)
}

// complete handles tab when no menu is open: an empty input takes the
// suggestion, and a partial command or path is completed or offered as a menu.
func (m *model) complete() {
	value := m.input.Value()
	if strings.TrimSpace(value) == "" {
		m.SetInput(suggestion)
		return
	}
	m.menuClosed = false
	m.refreshMenu()
	word := lastWord(value)
	if len(m.menu) == 0 && word != "" && !strings.HasPrefix(word, "@") && !strings.HasPrefix(value, "/") {
		m.menu = m.matchFiles(word)
	}
	switch len(m.menu) {
	case 0:
		m.hint = "nothing to complete · @ for files, / for commands"
	case 1:
		m.acceptMenu()
	}
}

// matchFiles lists files containing query, those starting with it first.
func (m *model) matchFiles(query string) []menuItem {
	query = strings.ToLower(query)
	var prefixed, others []menuItem
	for _, file := range m.files {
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
	item := m.menu[m.menuCursor]
	value := m.input.Value()
	m.pushUndo(value)
	if strings.HasPrefix(value, "/") {
		m.SetInput(item.value + " ")
	} else {
		m.SetInput(strings.TrimSuffix(value, lastWord(value)) + "@" + item.value + " ")
	}
	m.menu = nil
}
