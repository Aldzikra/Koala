package tui

import (
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/pkg/logger"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var shortcuts = [][2]string{
	{"/ commands", "@ file paths"},
	{"tab complete, or use the suggestion", ""},
	{"↑ ↓ history", "ctrl+r search history"},
	{"esc interrupt", "esc esc clear input"},
	{"shift+tab cycle mode", "ctrl+o full tool output"},
	{"pgup pgdn, ctrl+↑ ctrl+↓ scroll", "end jump to newest"},
	{"ctrl+b sidebar (split)", "ctrl+l redraw"},
	{"alt+enter, ctrl+j, \\+enter newline", "ctrl+z suspend"},
	{"ctrl+a ctrl+e line start, end", "alt+← alt+→ word left, right"},
	{"ctrl+u ctrl+k ctrl+w delete", "ctrl+y paste deleted"},
	{"ctrl+_ undo", "ctrl+y paste deleted"},
	{"ctrl+c ctrl+c exit", "ctrl+d ctrl+d exit"},
}

func (m *model) View() string {
	if m.pager.active {
		return m.viewPager()
	}
	if m.turn.away {
		return ""
	}
	if m.split.enabled {
		return m.viewSplit()
	}
	var out []string
	if m.working() {
		out = append(out, m.workingView()...)
	}
	for _, queued := range m.turn.queue {
		first, _, _ := strings.Cut(queued, "\n")
		out = append(out, theme.Styles.Fur.Render(ansi.Truncate("  … "+render.Sanitize(first)+" (queued)", m.width-1, "…")))
	}
	out = append(out, "")
	out = append(out, m.statusBar())

	if m.dialog != nil {
		out = append(out, m.viewDialog()...)
	} else {
		borderColor := theme.Ear
		if m.working() {
			borderColor = theme.Fur
		}
		panel := lipgloss.NewStyle().
			Border(lipgloss.Border{Left: "│"}).
			BorderForeground(borderColor).
			PaddingLeft(1)
		out = append(out, panel.Render(m.input.View()))
		out = append(out, m.viewFooter()...)
	}
	return strings.Join(out, "\n")
}

func (m *model) workingView() []string {
	var out []string
	if partial := m.turn.md.Preview(); partial != "" {
		if m.turn.inText {
			out = append(out, partial)
		} else {
			out = append(out, "", theme.Styles.EarBold.Render("koala ›")+" "+strings.TrimPrefix(partial, "  "))
		}
	}
	spinner := render.SpinnerFrames[m.turn.frame%len(render.SpinnerFrames)]
	status := "thinking…"
	suffix := fmt.Sprintf("(%ds · esc to interrupt)", int(m.currentTime().Sub(m.turn.started).Seconds()))
	if m.turn.status != nil {
		status = m.turn.status.Text(m.currentTime())
		if m.turn.status.phase == phaseWaiting {
			suffix = "(waiting for you)"
		}
	}
	out = append(out, "", theme.Styles.EarBold.Render(spinner+" "+status)+theme.Styles.Fur.Render(" "+suffix))
	return out
}

// statusBar renders the one-line nose strip above the input panel. It only
// reads state; git is refreshed asynchronously by loadGit.
func (m *model) statusBar() string {
	segments := []string{"koala"}
	if count := len(m.split.side.security); count > 0 {
		segments = append(segments, "! "+itoa(count))
	}
	if m.git.isRepo {
		branch := render.Sanitize(m.git.branch)
		if branch == "" {
			branch = "detached"
		}
		segments = append(segments, fmt.Sprintf("%s +%d ~%d -%d", branch, m.git.staged, m.git.modified, m.git.deleted))
	}
	if len(m.git.conflict.files) > 0 {
		segments = append(segments, m.git.conflict.segment())
	}
	if m.width >= 60 {
		if model := render.Sanitize(m.app.Cfg.Active().Model); model != "" {
			segments = append(segments, model)
		}
		segments = append(segments, formatTokens(m.turn.usage.InputTokens+m.turn.usage.OutputTokens)+" tok")
	}
	segments = append(segments, map[permissionMode]string{
		modeAsk: "ask", modeEdits: "edits", modePlan: "plan", modeAll: "all",
	}[m.perm.mode])

	line := " " + strings.Join(segments, " │ ") + " "
	line = ansi.Truncate(line, max(m.width, 1), "…")
	if width := lipgloss.Width(line); width < m.width {
		line += strings.Repeat(" ", m.width-width)
	}
	return theme.Styles.NoseBar.Render(line)
}

func formatTokens(n int) string {
	if n >= 1_000_000 {
		value := strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1_000_000), ".0")
		return value + "M"
	}
	if n < 1000 {
		return fmt.Sprintf("%d", n)
	}
	value := strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1000), ".0")
	return value + "k"
}

func (m *model) viewDialog() []string {
	return m.dialogCardLines(max(min(m.width, 96), 40), m.dialogPreview())
}

// dialogCardLines draws the permission card at width. The caller supplies the
// preview window, so the inline pager can pass the whole preview while normal
// rendering passes the scrolled one.
func (m *model) dialogCardLines(width int, preview []string) []string {
	inner := width - 2
	out := []string{
		theme.Styles.Ear.Render("┌┄ ") + theme.Styles.EarBold.Render("permission") +
			theme.Styles.Ear.Render(" "+strings.Repeat("┄", max(inner-13, 0))+"┐"),
	}
	add := func(text string) {
		content := " " + text
		if lipgloss.Width(content) > inner {
			content = " " + ansi.Truncate(text, inner-1, "…")
		}
		pad := inner - lipgloss.Width(content)
		out = append(out, theme.Styles.Ear.Render("┆")+content+strings.Repeat(" ", max(pad, 0))+theme.Styles.Ear.Render("┆"))
	}

	name := m.dialog.req.Tool
	add("koala wants to run " + theme.Styles.Bark.Render("["+render.ToolCategory(name, m.dialog.req.Args)+"]") + " " + theme.Styles.Bold.Render(render.ToolLabel(name, m.dialog.req.Args)))
	for _, line := range preview {
		add(line)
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
	add(theme.Styles.Fur.Render("↑↓ select · enter confirm · esc cancel · ctrl+o view full context"))
	out = append(out, theme.Styles.Ear.Render("└"+strings.Repeat("┄", max(inner, 0))+"┘"))
	return out
}

func (m *model) viewFooter() []string {
	switch {
	case m.search.active:
		return []string{"  " + theme.Styles.Bark.Render("search history: ") + m.search.query + "▏" + theme.Styles.Fur.Render("  ctrl+r older · enter accept · esc cancel")}
	case len(m.menu.items) > 0:
		// Keep the highlighted row visible in a window of maxMenuRows.
		start := max(0, min(m.menu.cursor-maxMenuRows+1, len(m.menu.items)-maxMenuRows))
		var out []string
		for i := start; i < min(start+maxMenuRows, len(m.menu.items)); i++ {
			item := m.menu.items[i]
			line := ansi.Truncate(fmt.Sprintf("  %-14s %s", item.value, item.help), m.width-1, "…")
			if i == m.menu.cursor {
				out = append(out, theme.Styles.NoseBar.Render(line))
			} else {
				out = append(out, theme.Styles.Fur.Render(line))
			}
		}
		return out
	case m.menu.showHelp:
		var out []string
		for _, row := range shortcuts {
			out = append(out, theme.Styles.Fur.Render(ansi.Truncate(fmt.Sprintf("  %-38s %s", row[0], row[1]), m.width-1, "…")))
		}
		return out
	}

	left := theme.Styles.Fur.Render("  ? help · / commands · @ files · shift+tab mode")
	if m.editor.hint == "" {
		return []string{left}
	}
	right := theme.Styles.Fur.Render(m.editor.hint)
	gap := m.width - 2 - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return []string{left}
	}
	return []string{left + strings.Repeat(" ", gap) + right}
}

// --- scrollback ---------------------------------------------------------

func renderFullOutput(text string) string {
	text = strings.TrimSpace(render.Sanitize(logger.RedactString(text)))
	return theme.Styles.Fur.Render("│    full output") + "\n" + text
}

func errorLine(message string) string {
	return render.ErrorLine(logger.RedactString(message))
}

func renderHelp() string {
	helpCommands := make([]render.HelpCommand, len(commands))
	for i, command := range commands {
		helpCommands[i] = render.HelpCommand{Name: command.value, Help: command.help}
	}
	return render.Help(helpCommands, shortcuts)
}
