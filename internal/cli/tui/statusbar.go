package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
)

func (m *model) splitStatusBar() string {
	segments := []string{"koala"}
	if m.git.isRepo {
		branch := render.Sanitize(m.git.branch)
		switch {
		case m.git.noCommits:
			branch = "(no commits)"
		case branch == "":
			branch = "detached"
		}
		segments = append(segments, fmt.Sprintf("%s +%d ~%d -%d", branch, m.git.staged, m.git.modified, m.git.deleted))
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

	left := " " + strings.Join(segments, " │ ")
	right := "ctrl+b sidebar · ctrl+o output "
	if m.width < 90 {
		right = ""
	}
	gap := m.width - ansi.StringWidth(left) - ansi.StringWidth(right)
	if gap < 1 {
		right = ""
		gap = max(m.width-ansi.StringWidth(left), 1)
	}
	line := left + strings.Repeat(" ", gap) + right
	line = ansi.Truncate(line, max(m.width, 1), "…")
	if pad := m.width - ansi.StringWidth(line); pad > 0 {
		line += strings.Repeat(" ", pad)
	}
	rendered := theme.Styles.NoseBar.Render(line)
	if right != "" {
		// Keep the hint dim while the rest of the strip stays readable.
		rendered = theme.Styles.NoseBar.Render(left+strings.Repeat(" ", gap)) +
			theme.Styles.NoseBar.Foreground(theme.Fur).Render(right)
	}
	return rendered
}

func (m *model) splitFooter() []string {
	width := max(m.width, 1)
	switch {
	case m.search.active:
		return []string{"  " + theme.Styles.Bark.Render("search history: ") + m.search.query + "▏" + theme.Styles.Fur.Render("  ctrl+r older · enter accept · esc cancel")}
	case len(m.menu.items) > 0:
		start := max(0, min(m.menu.cursor-maxMenuRows+1, len(m.menu.items)-maxMenuRows))
		var out []string
		for i := start; i < min(start+maxMenuRows, len(m.menu.items)); i++ {
			item := m.menu.items[i]
			line := ansi.Truncate(fmt.Sprintf("  %-14s %s", item.value, item.help), width-1, "…")
			if i == m.menu.cursor {
				out = append(out, theme.Styles.NoseBar.Render(padLine(line, width)))
			} else {
				out = append(out, theme.Styles.Fur.Render(line))
			}
		}
		return out
	case m.menu.showHelp:
		var out []string
		for _, row := range shortcuts {
			out = append(out, theme.Styles.Fur.Render(ansi.Truncate(fmt.Sprintf("  %-38s %s", row[0], row[1]), width-1, "…")))
		}
		return out
	}
	left := theme.Styles.Fur.Render("  ? help · / commands · @ files · shift+tab mode · ctrl+b sidebar")
	if m.editor.hint == "" {
		return []string{left}
	}
	right := theme.Styles.Fur.Render(m.editor.hint)
	gap := width - 2 - ansi.StringWidth(left) - ansi.StringWidth(right)
	if gap < 1 {
		return []string{left}
	}
	return []string{left + strings.Repeat(" ", gap) + right}
}
