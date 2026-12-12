package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
)

func (m *model) syncViewport() {
	if !m.split.enabled {
		return
	}
	showSidebar := m.sidebarVisible()
	width, height := SplitViewportSize(m.width, m.height, m.input.Height(), m.footerHeight(), showSidebar)
	if m.pendingBar() {
		height = max(height-1, 1)
	}
	m.split.viewport.Width, m.split.viewport.Height = width, height
	content := m.splitContent(width)
	m.split.cardEnd = -1
	if m.dialog != nil {
		tail := 0
		if m.working() {
			tail = 2 // the blank line and the status line after the card
		}
		m.split.cardEnd = len(content) - 1 - tail
	}
	m.split.viewport.SetContent(strings.Join(content, "\n"))
	switch {
	case m.split.autoScroll:
		m.split.viewport.GotoBottom()
		if m.dialog != nil {
			m.split.dialogScrolled = m.dialog.opened
		}
	case m.dialog != nil && !m.split.dialogScrolled.Equal(m.dialog.opened):
		// A newly opened card gets one scroll to the bottom, then the user's
		// own scroll position is left alone.
		m.split.viewport.GotoBottom()
		m.split.dialogScrolled = m.dialog.opened
	}
}

// cardVisible reports whether the open card's last line is inside the viewport.
func (m *model) cardVisible() bool {
	if m.split.cardEnd < 0 {
		return true
	}
	top := m.split.viewport.YOffset
	return m.split.cardEnd >= top && m.split.cardEnd < top+m.split.viewport.Height
}

// pendingBar reports whether the fixed reminder belongs under the viewport.
func (m *model) pendingBar() bool {
	return m.dialog != nil && !m.cardVisible()
}

func (m *model) pendingBarLine() string {
	label := " permission pending · y allow · n deny · end to show card"
	return theme.Styles.Ear.Render(ansi.Truncate(label, max(m.width-1, 10), "…"))
}

func (m *model) splitContent(width int) []string {
	lines := m.transcriptLines(width)
	for _, queued := range m.turn.queue {
		first, _, _ := strings.Cut(queued, "\n")
		lines = append(lines, theme.Styles.Fur.Render(ansi.Truncate("  … "+render.Sanitize(first)+" (queued)", max(width-1, 10), "…")))
	}
	if m.dialog != nil {
		lines = append(lines, "")
		lines = append(lines, m.splitDialog(width)...)
	}
	if m.working() {
		status := "thinking…"
		suffix := fmt.Sprintf("(%ds · esc to interrupt)", int(m.currentTime().Sub(m.turn.started).Seconds()))
		if m.turn.status != nil {
			status = m.turn.status.Text(m.currentTime())
			if m.turn.status.phase == phaseWaiting {
				suffix = "(waiting for you)"
			}
		}
		lines = append(lines, "", theme.Styles.EarBold.Render(render.SpinnerFrames[m.turn.frame%len(render.SpinnerFrames)]+" "+status)+theme.Styles.Fur.Render(" "+suffix))
	}
	if len(lines) == 0 {
		lines = []string{theme.Styles.Fur.Render("  ask koala anything · / commands · ? help")}
	}
	return lines
}

func (m *model) viewSplit() string {
	m.syncViewport()
	showSidebar := m.sidebarVisible()
	convWidth := m.width
	if showSidebar {
		convWidth -= sidebarWidth
	}
	middle := m.middleHeight()
	if m.pendingBar() {
		middle = max(middle-1, 3)
	}
	viewportHeight := middle - 2

	// Every region is a rounded box. Nothing paints a background: inner
	// styled spans end with an ANSI reset that would cut a fill into patches.
	convLines := strings.Split(m.split.viewport.View(), "\n")
	if !m.split.autoScroll && m.dialog == nil && len(convLines) > 0 {
		inner := max(convWidth-4, 10)
		label := ansi.Truncate("↓ new output (end)", inner, "…")
		convLines[len(convLines)-1] = strings.Repeat(" ", max(inner-ansi.StringWidth(label), 0)) + theme.Styles.Ear.Render(label)
	}
	body := box(convLines, convWidth, middle, "koala", theme.Rim)
	if showSidebar {
		side := strings.Split(renderSidebarAt(m.split.side, m.git, m.turn.usage, sidebarContentW, viewportHeight, m.currentTime()), "\n")
		body = lipgloss.JoinHorizontal(lipgloss.Top, body, box(side, sidebarWidth, middle, "repo", theme.Rim))
	}
	body = fitHeight(body, middle)

	input := m.splitInput()
	footer := m.splitFooter()
	out := []string{m.splitStatusBar(), body}
	if m.pendingBar() {
		out = append(out, m.pendingBarLine())
	}
	out = append(out, input...)
	out = append(out, footer...)
	return fitHeight(strings.Join(out, "\n"), m.height)
}

func (m *model) splitInput() []string {
	color := theme.Ear
	if m.working() {
		color = theme.Rim
	}
	lines := strings.Split(m.input.View(), "\n")
	return strings.Split(box(lines, m.width, len(lines)+2, "", color), "\n")
}

// box draws lines inside a rounded border of exactly width×height cells,
// with an optional title in the top edge and one column of inner padding.
func box(lines []string, width, height int, title string, color lipgloss.Color) string {
	width = max(width, 6)
	height = max(height, 2)
	inner := width - 4
	edge := lipgloss.NewStyle().Foreground(color)

	top := "╭" + strings.Repeat("─", width-2) + "╮"
	if title != "" && ansi.StringWidth(title)+4 <= width-2 {
		label := " " + title + " "
		top = edge.Render("╭─") + theme.Styles.EarBold.Render(label) +
			edge.Render(strings.Repeat("─", width-4-ansi.StringWidth(label))+"╮")
	} else {
		top = edge.Render(top)
	}

	out := make([]string, 0, height)
	out = append(out, top)
	for i := 0; i < height-2; i++ {
		content := ""
		if i < len(lines) {
			content = ansi.Truncate(lines[i], inner, "…")
		}
		out = append(out, edge.Render("│")+" "+padLine(content, inner)+" "+edge.Render("│"))
	}
	out = append(out, edge.Render("╰"+strings.Repeat("─", width-2)+"╯"))
	return strings.Join(out, "\n")
}

func fitHeight(text string, height int) string {
	lines := strings.Split(text, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func (m *model) splitDialog(width int) []string {
	card := max(min(width-2, 96), 40)
	inner := card - 2
	out := []string{
		theme.Styles.Ear.Render("┌┄ ") + theme.Styles.EarBold.Render("permission") +
			theme.Styles.Ear.Render(" "+strings.Repeat("┄", max(inner-13, 0))+"┐"),
	}
	add := func(text string) {
		content := " " + text
		if ansi.StringWidth(content) > inner {
			content = " " + ansi.Truncate(text, inner-1, "…")
		}
		pad := inner - ansi.StringWidth(content)
		out = append(out, theme.Styles.Ear.Render("┆")+content+strings.Repeat(" ", max(pad, 0))+theme.Styles.Ear.Render("┆"))
	}

	name := m.dialog.req.Tool
	add("koala wants to run " + theme.Styles.Bark.Render("["+render.ToolCategory(name, m.dialog.req.Args)+"]") + " " + theme.Styles.Bold.Render(render.ToolLabel(name, m.dialog.req.Args)))
	for _, line := range m.dialogPreview() {
		add("┆ " + line)
	}
	add("")

	if _, destructive := dialogDestructive(m.dialog.req); destructive {
		add(theme.Styles.Honey.Render("! destructive: type the branch name to continue"))
		add("branch: " + m.dialog.confirmInput + "▏")
	}

	for i, option := range m.options() {
		enabled := i != 0 || !m.destructiveBlocked()
		line := option
		switch {
		case i == m.dialog.cursor && enabled:
			add(theme.Styles.NoseBar.Render(" " + line + " "))
			continue
		case i == m.dialog.cursor:
			line = theme.Styles.Fur.Render(line + " (type the branch name)")
		case !enabled:
			line = theme.Styles.Fur.Render(line)
		}
		add("  " + line)
	}
	add(theme.Styles.Fur.Render("↑↓ select · enter confirm · esc cancel"))
	out = append(out, theme.Styles.Ear.Render("└"+strings.Repeat("┄", max(inner, 0))+"┘"))
	return out
}
