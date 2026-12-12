package tui

import (
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/pkg/gitsec"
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
	github githubSnapshot
	offset int
	// security holds the open findings, worst first.
	security []gitsec.Finding
	// audit records whether those findings are still current.
	audit auditThrottle
}

var splitCommitPattern = regexp.MustCompile(`^\d+\.\s+(.+)$`)

// renderSidebar lays out BRANCH, CHANGES, CONFLICT, PR, PLAN, CONTEXT and
// SECURITY for the given content width and height. Height includes the section
// padding, so callers pass the visible text height. It only reads state.
func renderSidebar(s sidebarState, git gitSnapshot, usage assistant.Usage, width, height int) string {
	return renderSidebarAt(s, git, usage, width, height, time.Time{})
}

func renderSidebarAt(s sidebarState, git gitSnapshot, usage assistant.Usage, width, height int, now time.Time) string {
	lines, securityStart, securityEnd := sidebarSectionsAt(s, git, usage, width, now)
	height = max(height, 0)

	offset := clamp(s.offset, 0, max(len(lines)-height, 0))
	visible := lines[offset:]
	if len(visible) > height {
		visible = visible[:height]
	}
	// Keep a reminder on the last visible line when the SECURITY section fell
	// below the fold.
	if securityEnd > securityStart && len(visible) > 0 &&
		(securityEnd <= offset || securityStart >= offset+len(visible)) {
		visible[len(visible)-1] = securityFoldLine(len(s.security))
	}
	for len(visible) < height {
		visible = append(visible, "")
	}
	for i, line := range visible {
		visible[i] = padLine(ansi.Truncate(line, max(width, 1), "…"), width)
	}
	return strings.Join(visible, "\n")
}

func securityFoldLine(count int) string {
	if count == 0 {
		return theme.Styles.Fur.Render("security check stale · /security")
	}
	return theme.Styles.DiffDel.Render("! " + itoa(count) + " security issue(s) · /security")
}

func sidebarSections(s sidebarState, git gitSnapshot, usage assistant.Usage, width int, now time.Time) []string {
	lines, _, _ := sidebarSectionsAt(s, git, usage, width, now)
	return lines
}

func sidebarSectionsAt(s sidebarState, git gitSnapshot, usage assistant.Usage, width int, now time.Time) ([]string, int, int) {
	var lines []string
	add := func(line string) { lines = append(lines, line) }
	// Sections are separated by a thin rule inside the sidebar box.
	blank := func() {
		if len(lines) > 0 && lines[len(lines)-1] != "" {
			add("")
			add(theme.Styles.Line.Render(strings.Repeat("─", max(width, 1))))
		}
	}

	sidebarBranch(add, git, s.github)
	sidebarChanges(add, blank, git, width, now)
	sidebarConflict(add, blank, git.conflict)
	sidebarGitHub(add, blank, s.github, width)
	sidebarPlan(add, blank, s)
	sidebarContext(add, blank, git, usage)
	securityStart := len(lines)
	sidebarSecurity(add, blank, s, width, now)
	return lines, securityStart, len(lines)
}

func sidebarBranch(add func(string), git gitSnapshot, github githubSnapshot) {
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
		// The open PR's base wins; otherwise use the repository default. A
		// branch is never its own base, even when its upstream is the same.
		base := github.base
		if base == "" {
			base = git.base
		}
		base = render.Sanitize(base)
		if base != "" {
			tail += theme.Styles.Fur.Render(" · base " + base)
		}
		add(ahead + tail)
	}
}

func sidebarGitHub(add func(string), blank func(), snapshot githubSnapshot, width int) {
	blank()
	add(theme.Styles.EarBold.Render("PR"))
	if !snapshot.available {
		add(theme.Styles.Fur.Render("gh not available"))
		return
	}
	if snapshot.reviews > 0 {
		add(theme.Styles.Honey.Render("reviews requested: " + itoa(snapshot.reviews) + " · /review"))
	}
	if snapshot.number == 0 {
		add(theme.Styles.Fur.Render("no open pull request"))
		return
	}
	state := strings.ToLower(snapshot.state)
	stateStyle := theme.Styles.Fur
	switch state {
	case "open":
		stateStyle = theme.Styles.Sprout
	case "merged":
		stateStyle = theme.Styles.ToolLavBold
	case "closed":
		stateStyle = theme.Styles.Ember
	}
	if snapshot.draft {
		stateStyle = theme.Styles.Shade
	}
	line := theme.Styles.ToolGitHubBold.Render("#"+itoa(snapshot.number)) + " " + stateStyle.Render(state)
	if review := strings.ReplaceAll(strings.ToLower(snapshot.review), "_", " "); review != "" {
		line += theme.Styles.Fur.Render(" · review: " + render.Sanitize(review))
	}
	add(line)
	if state == "merged" {
		sidebarMerged(add, width)
	}
	if len(snapshot.checks) == 0 {
		add(theme.Styles.Fur.Render("checks -"))
		return
	}
	ok, failed, running, skipped := githubCheckCounts(snapshot.checks)
	parts := []string{
		theme.Styles.Sprout.Render("✓" + itoa(ok)),
		theme.Styles.Ember.Render("✗" + itoa(failed)),
		theme.Styles.Honey.Render("●" + itoa(running)),
	}
	if skipped > 0 {
		parts = append(parts, theme.Styles.Fur.Render("-"+itoa(skipped)))
	}
	add(theme.Styles.Fur.Render("checks ") + strings.Join(parts, " "))
	for _, check := range snapshot.checks {
		if checkState(check) == checkFailed {
			add(theme.Styles.Ember.Render("✗ " + render.Sanitize(check.Name)))
		}
	}
}

func sidebarChanges(add func(string), blank func(), git gitSnapshot, width int, now time.Time) {
	blank()
	changed := max(git.modified, 0)
	header := "  " + itoa(git.staged) + " staged · " + itoa(changed) +
		" changed · " + itoa(git.untracked) + " untracked"
	add(theme.Styles.EarBold.Render("CHANGES") + theme.Styles.Fur.Render(header))
	if !git.isRepo {
		add(theme.Styles.Fur.Render("nothing to compare"))
	} else if len(git.files) == 0 {
		add(theme.Styles.Fur.Render("working tree clean"))
	} else {
		show := min(len(git.files), sidebarMaxFiles)
		for _, file := range git.files[:show] {
			add(renderSidebarFile(file, width, now))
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
	add(theme.Styles.Fur.Render("undo " + itoa(git.undoable) + " · /undo"))
}

func renderSidebarFile(file fileState, width int, now time.Time) string {
	path := render.Sanitize(file.Path)
	letter, staged, conflict := render.FileStatus(statusByte(file.Index), statusByte(file.Work))
	if letter == "" {
		letter = "?"
	}
	codeWidth := lipglossWidth(letter)
	prefix := strings.Repeat(" ", max(2-codeWidth, 0))
	pathStyle := theme.Styles.Text
	if recentChange(file.ChangedAt, now) {
		pathStyle = theme.Styles.EarBold
	}
	path = truncateLeft(path, max(width-3, 1))
	return prefix + render.FileStatusStyle(letter, staged, conflict) + " " + pathStyle.Render(path)
}

func statusByte(code string) byte {
	if code == "" {
		return '.'
	}
	return code[0]
}

func recentChange(changedAt, now time.Time) bool {
	if changedAt.IsZero() {
		return false
	}
	elapsed := now.Sub(changedAt)
	return elapsed >= 0 && elapsed < statusHighlight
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

// sidebarMerged points at the cleanup of a branch merged on GitHub.
func sidebarMerged(add func(string), width int) {
	const hint = "merged · /cleanup to delete branch"
	for _, line := range strings.Split(ansi.Wrap(hint, max(width, 10), ""), "\n") {
		add(theme.Styles.ToolLav.Render(line))
	}
}
