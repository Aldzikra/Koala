package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
)

type barSegment struct {
	plain  string
	styled string
}

func barText(text string) barSegment {
	return barSegment{plain: text, styled: theme.Styles.NoseBar.Render(text)}
}

func joinBar(segments []barSegment) (string, string) {
	var plain, styled strings.Builder
	for i, segment := range segments {
		if i > 0 {
			plain.WriteString(" │ ")
			styled.WriteString(theme.Styles.NoseBar.Render(" │ "))
		}
		plain.WriteString(segment.plain)
		styled.WriteString(segment.styled)
	}
	return plain.String(), styled.String()
}

func (m *model) splitStatusBar() string {
	segments := []barSegment{barText("koala")}
	if count := len(m.split.side.security); count > 0 {
		segments = append(segments, securitySegment(count))
	}
	if m.git.isRepo {
		segments = append(segments, m.branchSegment())
	}
	if len(m.git.conflict.files) > 0 {
		segments = append(segments, barText(m.git.conflict.segment()))
	}
	if m.width >= 60 {
		if model := render.Sanitize(m.app.Cfg.Active().Model); model != "" {
			segments = append(segments, barText(model))
		}
		segments = append(segments, barText(formatTokens(m.turn.usage.InputTokens+m.turn.usage.OutputTokens)+" tok"))
	}
	segments = append(segments, barText(map[permissionMode]string{
		modeAsk: "ask", modeEdits: "edits", modePlan: "plan", modeAll: "all",
	}[m.perm.mode]))

	leftPlain, leftStyled := joinBar(segments)
	leftPlain = " " + leftPlain
	leftStyled = theme.Styles.NoseBar.Render(" ") + leftStyled
	right := "ctrl+b sidebar · ctrl+o output "
	if m.width < 90 {
		right = ""
	}
	gap := m.width - ansi.StringWidth(leftPlain) - ansi.StringWidth(right)
	if gap < 1 {
		right = ""
		gap = max(m.width-ansi.StringWidth(leftPlain), 1)
	}
	bar := theme.Styles.NoseBar
	out := leftStyled + bar.Render(strings.Repeat(" ", gap))
	if right != "" {
		out += bar.Foreground(theme.Fur).Render(right)
	}
	if pad := m.width - ansi.StringWidth(leftPlain) - gap - ansi.StringWidth(right); pad > 0 {
		out += bar.Render(strings.Repeat(" ", pad))
	}
	return ansi.Truncate(out, max(m.width, 1), "…")
}

func (m *model) branchSegment() barSegment {
	branch := render.Sanitize(m.git.branch)
	switch {
	case m.git.noCommits:
		branch = "(no commits)"
	case branch == "":
		branch = "detached"
	}
	counts := countFileStatuses(m.git.files)
	plain := branch + fmt.Sprintf("  A%d M%d U%d D%d", counts.added, counts.modified, counts.untracked, counts.deleted)

	bar := theme.Styles.NoseBar
	styled := bar.Render(branch + "  ")
	styled += bar.Bold(true).Foreground(theme.Diff.Add).Render("A") + bar.Render(itoa(counts.added)+" ")
	styled += bar.Bold(true).Foreground(theme.Diff.Mod).Render("M") + bar.Render(itoa(counts.modified)+" ")
	styled += bar.Foreground(theme.Diff.Add).Render("U") + bar.Render(itoa(counts.untracked)+" ")
	styled += bar.Bold(true).Foreground(theme.Diff.Del).Render("D") + bar.Render(itoa(counts.deleted))
	return barSegment{plain: plain, styled: styled}
}

type fileCounts struct {
	added     int
	modified  int
	untracked int
	deleted   int
}

func countFileStatuses(files []fileState) fileCounts {
	var counts fileCounts
	for _, file := range files {
		letter, _, conflict := render.FileStatus(statusByte(file.Index), statusByte(file.Work))
		if conflict {
			counts.modified++
			continue
		}
		letter = strings.TrimPrefix(letter, "±")
		switch letter {
		case "A":
			counts.added++
		case "M", "R", "C":
			counts.modified++
		case "U":
			counts.untracked++
		case "D":
			counts.deleted++
		}
	}
	return counts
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
	left := theme.Styles.Fur.Render("  ? help · / commands · @ files · shift+tab mode · ctrl+b sidebar · ctrl+l redraw")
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
