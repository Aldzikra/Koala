package tui

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
)

const (
	sidebarWidth    = 34
	sidebarMaxFiles = 12
	sidebarBarCells = 14
	contextLimit    = 1_000_000
)

type planState int

const (
	planTodo planState = iota
	planNow
	planDone
	planFailed
)

// planItem is one line of the PLAN section.
type planItem struct {
	Text  string
	State planState
}

// sidebarState is the mutable part of the sidebar. Offset scrolls the content
// when it is taller than the panel.
type sidebarState struct {
	plan   []planItem
	offset int
}

var splitCommitPattern = regexp.MustCompile(`^\d+\.\s+(.+)$`)

// renderSidebar lays out BRANCH, CHANGES, PLAN and CONTEXT for the given
// content width and height. Height includes the section padding, so callers
// pass the visible text height. It only reads state.
func renderSidebar(s sidebarState, git gitSnapshot, usage assistant.Usage, width, height int) string {
	lines := sidebarSections(s, git, usage, width)
	height = max(height, 0)

	offset := clamp(s.offset, 0, max(len(lines)-height, 0))
	visible := lines[offset:]
	if len(visible) > height {
		visible = visible[:height]
	}
	for len(visible) < height {
		visible = append(visible, "")
	}
	for i, line := range visible {
		visible[i] = padLine(ansi.Truncate(line, max(width, 1), "…"), width)
	}
	return strings.Join(visible, "\n")
}

func sidebarSections(s sidebarState, git gitSnapshot, usage assistant.Usage, width int) []string {
	var lines []string
	add := func(line string) { lines = append(lines, line) }
	// Sections are separated by a thin rule inside the sidebar box.
	blank := func() {
		if len(lines) > 0 && lines[len(lines)-1] != "" {
			add("")
			add(theme.Styles.Line.Render(strings.Repeat("─", max(width, 1))))
		}
	}

	sidebarBranch(add, git)
	sidebarChanges(add, blank, git, width)
	sidebarPlan(add, blank, s)
	sidebarContext(add, blank, git, usage)
	return lines
}

func sidebarBranch(add func(string), git gitSnapshot) {
	add(theme.Styles.EarBold.Render("BRANCH"))
	branch := render.Sanitize(git.branch)
	switch {
	case !git.isRepo:
		add(theme.Styles.Fur.Render("not a git repo"))
	case git.noCommits:
		add(theme.Styles.Bold.Render("(no commits)"))
	case branch == "" || branch == "(detached)":
		add(theme.Styles.Bold.Render("(detached)"))
	default:
		line := theme.Styles.Bold.Render(branch)
		if upstream := render.Sanitize(git.upstream); upstream != "" {
			line += theme.Styles.Fur.Render(" → " + upstream)
		}
		add(line)
	}
	if git.isRepo && !git.noCommits {
		ahead := theme.Styles.Fur.Render("↑0")
		if git.ahead > 0 {
			ahead = theme.Styles.Sprout.Render("↑" + itoa(git.ahead))
		}
		tail := theme.Styles.Fur.Render(" ↓" + itoa(git.behind))
		if git.base != "" {
			tail += theme.Styles.Fur.Render(" · base " + render.Sanitize(git.base))
		}
		add(ahead + tail)
	}
}

func sidebarChanges(add func(string), blank func(), git gitSnapshot, width int) {
	blank()
	add(theme.Styles.EarBold.Render("CHANGES") + theme.Styles.Fur.Render("  staged "+itoa(git.staged)+" · work "+itoa(git.modified)))
	if !git.isRepo {
		add(theme.Styles.Fur.Render("nothing to compare"))
	} else if len(git.files) == 0 {
		add(theme.Styles.Fur.Render("working tree clean"))
	} else {
		show := min(len(git.files), sidebarMaxFiles)
		for _, file := range git.files[:show] {
			add(renderSidebarFile(file, width))
		}
		if rest := len(git.files) - show; rest > 0 {
			add(theme.Styles.Fur.Render("… +" + itoa(rest) + " more"))
		}
	}
}

func sidebarPlan(add func(string), blank func(), s sidebarState) {
	blank()
	add(theme.Styles.EarBold.Render("PLAN"))
	if len(s.plan) == 0 {
		add(theme.Styles.Fur.Render("no active plan"))
	} else {
		for _, item := range s.plan {
			add(renderPlanItem(item))
		}
	}
}

func sidebarContext(add func(string), blank func(), git gitSnapshot, usage assistant.Usage) {
	blank()
	add(theme.Styles.EarBold.Render("CONTEXT"))
	total := usage.InputTokens + usage.OutputTokens
	add(theme.Styles.Ear.Render(tokenBar(total, contextLimit)))
	add(theme.Styles.Fur.Render(formatTokens(total) + " / " + formatTokens(contextLimit)))
	add(theme.Styles.Fur.Render("backups " + itoa(git.backups)))
}

func renderSidebarFile(file fileState, width int) string {
	path := render.Sanitize(file.Path)
	code, style := "  ", theme.Styles.Fur
	switch {
	case file.Index == "?" && file.Work == "?":
		code = "??"
	case file.Index != "." && file.Index != "" && file.Index != "?":
		code = file.Index + " "
		style = theme.Styles.DiffAdd
	case file.Work == "D":
		code = " D"
		style = theme.Styles.DiffDel
	case file.Work != "." && file.Work != "":
		code = " " + file.Work
		style = theme.Styles.DiffMod
	}
	if file.Index == "D" || file.Work == "D" {
		style = theme.Styles.DiffDel
	}
	prefix := style.Render(code) + " "
	path = truncateLeft(path, max(width-lipglossWidth(code)-1, 1))
	return prefix + style.Render(path)
}

func renderPlanItem(item planItem) string {
	mark, style := "[ ]", theme.Styles.Fur
	switch item.State {
	case planNow:
		mark, style = "[>]", theme.Styles.Ear
	case planDone:
		mark, style = "[x]", theme.Styles.Sprout
	case planFailed:
		mark, style = "[!]", theme.Styles.Ember
	}
	return style.Render(mark) + " " + theme.Styles.Fur.Render(render.Sanitize(item.Text))
}

func tokenBar(total, limit int) string {
	if limit <= 0 {
		limit = contextLimit
	}
	used := clamp(int(float64(total)/float64(limit)*sidebarBarCells+0.5), 0, sidebarBarCells)
	return strings.Repeat("█", used) + strings.Repeat("░", sidebarBarCells-used)
}

// truncateLeft keeps the file name visible when a path does not fit.
func truncateLeft(path string, width int) string {
	width = max(width, 1)
	if lipglossWidth(path) <= width {
		return path
	}
	if width <= 1 {
		return "…"
	}
	runes := []rune(path)
	keep := min(width-2, len(runes)) // "…/" occupies two cells
	for keep > 0 && lipglossWidth("…/"+string(runes[len(runes)-keep:])) > width {
		keep--
	}
	if keep <= 0 {
		return "…"
	}
	return "…/" + strings.TrimLeft(string(runes[len(runes)-keep:]), "/")
}

func padLine(line string, width int) string {
	if gap := width - lipglossWidth(line); gap > 0 {
		return line + strings.Repeat(" ", gap)
	}
	return line
}

func lipglossWidth(text string) int {
	return ansi.StringWidth(text)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	negative := n < 0
	if negative {
		n = -n
	}
	var digits [20]byte
	pos := len(digits)
	for n > 0 {
		pos--
		digits[pos] = byte('0' + n%10)
		n /= 10
	}
	if negative {
		pos--
		digits[pos] = '-'
	}
	return string(digits[pos:])
}

func clamp(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
