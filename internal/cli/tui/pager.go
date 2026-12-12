// pager.go is the inline-mode full-context view. Inline mode has no viewport,
// so a temporary alternate screen shows the current turn and the whole card.
package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/cli/theme"
)

type pagerState struct {
	active bool
	offset int
	lines  []string
}

func (m *model) pagerHeight() int { return max(m.height-1, 3) }

func (m *model) pagerMaxOffset() int {
	return max(len(m.pager.lines)-m.pagerHeight(), 0)
}

// openPager builds the alternate-screen content from data already in the
// model: the current turn's printed output and the dialog's full preview.
func (m *model) openPager() tea.Cmd {
	if m.dialog == nil || m.split.enabled || m.pager.active {
		return nil
	}
	var lines []string
	if raw := strings.TrimRight(m.turn.inlineRaw.String(), "\n"); raw != "" {
		lines = strings.Split(raw, "\n")
	}
	lines = append(lines, "")
	lines = append(lines, m.dialogCardLines(max(min(m.width, 96), 40), m.dialog.preview)...)
	m.pager = pagerState{active: true, lines: lines}
	m.pager.offset = m.pagerMaxOffset()
	return tea.EnterAltScreen
}

func (m *model) closePager() tea.Cmd {
	if !m.pager.active {
		return nil
	}
	m.pager = pagerState{}
	return tea.ExitAltScreen
}

func (m *model) scrollPager(delta int) {
	m.pager.offset = clamp(m.pager.offset+delta, 0, m.pagerMaxOffset())
}

func (m *model) pagerKey(msg tea.KeyMsg) tea.Cmd {
	page := m.pagerHeight()
	switch msg.String() {
	case "q", "esc", "ctrl+c", "ctrl+o":
		return m.closePager()
	case "pgup", "ctrl+u":
		m.scrollPager(-page)
	case "pgdown", "ctrl+d":
		m.scrollPager(page)
	case "up", "ctrl+p", "k":
		m.scrollPager(-1)
	case "down", "ctrl+n", "j":
		m.scrollPager(1)
	case "home":
		m.pager.offset = 0
	case "end":
		m.pager.offset = m.pagerMaxOffset()
	}
	return nil
}

func (m *model) viewPager() string {
	height := m.pagerHeight()
	start := clamp(m.pager.offset, 0, m.pagerMaxOffset())
	m.pager.offset = start
	end := min(start+height, len(m.pager.lines))
	lines := make([]string, 0, height+1)
	for _, line := range m.pager.lines[start:end] {
		lines = append(lines, ansi.Truncate(line, max(m.width, 20), "…"))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	lines = append(lines, theme.Styles.Fur.Render("  pgup/pgdn scroll · q/esc back · dialog stays open"))
	return strings.Join(lines, "\n")
}
