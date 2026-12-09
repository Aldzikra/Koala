package tui

import (
	"os"
	"strings"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
)

// clipboardWriter is the small surface /copy needs, so tests can supply a
// failing or recording clipboard.
type clipboardWriter interface {
	WriteAll(text string) error
}

type clipboardFunc func(string) error

func (f clipboardFunc) WriteAll(text string) error { return f(text) }

var systemClipboard clipboardWriter = clipboardFunc(clipboard.WriteAll)

// CopyAnswer copies the last raw assistant answer to the clipboard. When the
// clipboard is unavailable it falls back to a temporary Markdown file and
// reports its path.
func (m *model) CopyAnswer() {
	answer := strings.TrimSpace(m.split.lastAnswer)
	if answer == "" {
		m.emit("  └─ " + theme.Styles.Fur.Render("nothing to copy yet"))
		return
	}
	if m.split.clipboard != nil {
		if err := m.split.clipboard.WriteAll(m.split.lastAnswer); err == nil {
			m.emit("  └─ " + theme.Styles.Sprout.Render("copied the last answer"))
			return
		}
	}

	file, err := os.CreateTemp("", "koala-answer-*.md")
	if err != nil {
		m.emit("  └─ " + errorLine("clipboard unavailable: "+err.Error()))
		return
	}
	path := file.Name()
	if _, err := file.WriteString(m.split.lastAnswer); err != nil {
		_ = file.Close()
		m.emit("  └─ " + errorLine("write answer: "+err.Error()))
		return
	}
	if err := file.Close(); err != nil {
		m.emit("  └─ " + errorLine("write answer: "+err.Error()))
		return
	}
	m.emit("  └─ " + theme.Styles.Honey.Render("clipboard unavailable · saved to "+render.Sanitize(path)))
}

// SetClipboard replaces the clipboard used by /copy.
func (m *model) SetClipboard(w ClipboardWriter) { m.split.clipboard = w }

// ClipboardWriter is the public clipboard surface used by tests.
type ClipboardWriter = clipboardWriter

// SetLastAnswer sets the raw answer /copy will use.
func (m *model) SetLastAnswer(answer string) { m.split.lastAnswer = answer }

// LastAnswer returns the raw answer /copy will use.
func (m *model) LastAnswer() string { return m.split.lastAnswer }

// Submit runs a command or message as if it had been typed.
func (m *model) Submit(text string) tea.Cmd { return m.submit(text) }
