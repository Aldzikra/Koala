package cli

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/assistant"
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
			add(lineS.Render(strings.Repeat("─", max(width, 1))))
		}
	}

	// BRANCH
	add(earB.Render("BRANCH"))
	branch := sanitize(git.branch)
	switch {
	case !git.isRepo:
		add(furS.Render("not a git repo"))
	case git.noCommits:
		add(bold.Render("(no commits)"))
	case branch == "" || branch == "(detached)":
		add(bold.Render("(detached)"))
	default:
		line := bold.Render(branch)
		if upstream := sanitize(git.upstream); upstream != "" {
			line += furS.Render(" → " + upstream)
		}
		add(line)
	}
	if git.isRepo && !git.noCommits {
		ahead := furS.Render("↑0")
		if git.ahead > 0 {
			ahead = sproutS.Render("↑" + itoa(git.ahead))
		}
		tail := furS.Render(" ↓" + itoa(git.behind))
		if git.base != "" {
			tail += furS.Render(" · base " + sanitize(git.base))
		}
		add(ahead + tail)
	}

	// CHANGES
	blank()
	add(earB.Render("CHANGES") + furS.Render("  staged "+itoa(git.staged)+" · work "+itoa(git.modified)))
	if !git.isRepo {
		add(furS.Render("nothing to compare"))
	} else if len(git.files) == 0 {
		add(furS.Render("working tree clean"))
	} else {
		show := min(len(git.files), sidebarMaxFiles)
		for _, file := range git.files[:show] {
			add(renderSidebarFile(file, width))
		}
		if rest := len(git.files) - show; rest > 0 {
			add(furS.Render("… +" + itoa(rest) + " more"))
		}
	}

	// PLAN
	blank()
	add(earB.Render("PLAN"))
	if len(s.plan) == 0 {
		add(furS.Render("no active plan"))
	} else {
		for _, item := range s.plan {
			add(renderPlanItem(item))
		}
	}

	// CONTEXT
	blank()
	add(earB.Render("CONTEXT"))
	total := usage.InputTokens + usage.OutputTokens
	add(earS.Render(tokenBar(total, contextLimit)))
	add(furS.Render(formatTokens(total) + " / " + formatTokens(contextLimit)))
	add(furS.Render("backups " + itoa(git.backups)))

	return lines
}

func renderSidebarFile(file fileState, width int) string {
	path := sanitize(file.Path)
	code, style := "  ", furS
	switch {
	case file.Index == "?" && file.Work == "?":
		code = "??"
	case file.Index != "." && file.Index != "" && file.Index != "?":
		code = file.Index + " "
		style = sproutS
	case file.Work == "D":
		code = " D"
		style = emberS
	case file.Work != "." && file.Work != "":
		code = " " + file.Work
		style = honeyS
	}
	if file.Index == "D" || file.Work == "D" {
		style = emberS
	}
	prefix := style.Render(code) + " "
	path = truncateLeft(path, max(width-lipglossWidth(code)-1, 1))
	return prefix + style.Render(path)
}

func renderPlanItem(item planItem) string {
	mark, style := "[ ]", furS
	switch item.State {
	case planNow:
		mark, style = "[>]", earS
	case planDone:
		mark, style = "[x]", sproutS
	case planFailed:
		mark, style = "[!]", emberS
	}
	return style.Render(mark) + " " + furS.Render(sanitize(item.Text))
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
