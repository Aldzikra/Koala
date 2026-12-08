package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	splitMinWidth   = 100
	maxTranscript   = 5000
	sidebarContentW = sidebarWidth - 4 // two border cells and one column of padding per side
)

type layoutMode int

const (
	layoutInline layoutMode = iota
	layoutSplit
)

func (l layoutMode) String() string {
	if l == layoutSplit {
		return "split"
	}
	return "inline"
}

// resolveLayout turns ui.layout into a concrete layout. The second return is
// true when an explicit split request cannot be honoured because stdout is not
// a terminal.
func resolveLayout(mode string, tty bool, width int) (layoutMode, bool) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "inline":
		return layoutInline, false
	case "split":
		if !tty {
			return layoutInline, true
		}
		return layoutSplit, false
	default:
		if tty && width >= splitMinWidth {
			return layoutSplit, false
		}
		return layoutInline, false
	}
}

// ResolveLayout is the public form of resolveLayout for tests.
func ResolveLayout(mode string, tty bool, width int) (string, bool) {
	layout, warn := resolveLayout(mode, tty, width)
	return layout.String(), warn
}

// SplitViewportSize returns the conversation viewport width and height for a
// terminal of totalWidth x totalHeight.
func SplitViewportSize(totalWidth, totalHeight, inputHeight, footerHeight int, sidebar bool) (int, int) {
	// status bar (1) + input box borders (2) sit outside the middle area.
	middle := totalHeight - 3 - max(inputHeight, 1) - max(footerHeight, 1)
	if middle < 3 {
		middle = 3
	}
	width := totalWidth - 4
	if SidebarVisible(totalWidth, sidebar) {
		width -= sidebarWidth
	}
	return max(width, 10), max(middle-2, 1)
}

// SidebarVisible reports whether the sidebar fits in the terminal.
func SidebarVisible(totalWidth int, toggled bool) bool {
	return toggled && totalWidth >= splitMinWidth
}

func (m *model) sidebarVisible() bool {
	return SidebarVisible(m.width, m.split.sidebar)
}

func (m *model) footerHeight() int {
	switch {
	case m.search.active:
		return 1
	case len(m.menu.items) > 0:
		return min(len(m.menu.items), maxMenuRows)
	case m.menu.showHelp:
		return len(shortcuts)
	}
	return 1
}

func (m *model) middleHeight() int {
	middle := m.height - 3 - max(m.input.Height(), 1) - m.footerHeight()
	return max(middle, 3)
}

// --- transcript ---------------------------------------------------------

type blockKind int

const (
	blockText blockKind = iota
	blockUser
	blockAssistant
	blockToolCall
	blockToolResult
)

type transcriptBlock struct {
	kind   blockKind
	raw    string
	tool   string
	args   json.RawMessage
	failed bool
}

func (b transcriptBlock) render(width int) []string {
	width = max(width, 20)
	switch b.kind {
	case blockUser:
		return userCard(b.raw, width)
	case blockAssistant:
		return assistantCard(b.raw, width)
	case blockToolCall:
		return []string{"", render.ToolCall(b.tool, b.args, width)}
	case blockToolResult:
		return strings.Split(render.ToolResult(b.tool, b.args, b.raw, b.failed, width), "\n")
	default:
		return wrapBlock(b.raw, width)
	}
}

func wrapBlock(text string, width int) []string {
	raw := strings.Split(text, "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		if ansi.StringWidth(line) <= width {
			out = append(out, line)
			continue
		}
		out = append(out, strings.Split(ansi.Wrap(line, width, ""), "\n")...)
	}
	return out
}

// renderAssistant renders raw Markdown at width without the leading blank.
func renderAssistant(raw string, width int) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	md := render.NewMarkdown(width)
	body := md.Write(raw)
	body += md.Flush()
	body = strings.TrimSuffix(body, "\n")
	lines := strings.Split(body, "\n")
	if len(lines) == 0 {
		return nil
	}
	lines[0] = theme.Styles.EarBold.Render("koala ›") + " " + strings.TrimPrefix(lines[0], "  ")
	return lines
}

// Message cards. Each message gets a coloured bar on the left so turns are
// easy to tell apart on any terminal theme; the user's card also gets a
// full-width band. The band only wraps sanitized plain text, so no inner ANSI
// reset can cut it.
var cardMargin = ""

func userCard(raw string, width int) []string {
	inner := max(width-3, 10)
	wrapped := strings.Split(ansi.Wrap(render.Sanitize(raw), inner, ""), "\n")
	pad := func(line string) string {
		return line + strings.Repeat(" ", max(inner-ansi.StringWidth(line), 0))
	}
	out := []string{cardMargin, theme.Styles.UserBar.Render("▌ ") + theme.Styles.UserBand.Bold(true).Foreground(theme.Fur).Render(pad("you"))}
	for _, line := range wrapped {
		out = append(out, theme.Styles.UserBar.Render("▌ ")+theme.Styles.UserBand.Render(pad(line)))
	}
	return out
}

func assistantCard(raw string, width int) []string {
	body := renderAssistant(raw, max(width-2, 10))
	if len(body) == 0 {
		return nil
	}
	// renderAssistant puts "koala ›" on the first line; give it its own row.
	first := strings.TrimPrefix(body[0], theme.Styles.EarBold.Render("koala ›")+" ")
	lines := []string{cardMargin, theme.Styles.Ear.Render("▎ ") + theme.Styles.EarBold.Render("koala")}
	if strings.TrimSpace(ansi.Strip(first)) != "" {
		lines = append(lines, theme.Styles.Ear.Render("▎ ")+first)
	}
	blank := 0
	for _, line := range body[1:] {
		if strings.TrimSpace(ansi.Strip(line)) == "" {
			blank++
			if blank > 1 {
				continue // collapse runs of empty Markdown lines
			}
		} else {
			blank = 0
		}
		lines = append(lines, theme.Styles.Ear.Render("▎ ")+strings.TrimPrefix(line, "  "))
	}
	for len(lines) > 2 && strings.TrimSpace(ansi.Strip(lines[len(lines)-1])) == "▎" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// emit sends a finished block to the inline scrollback or the split
// transcript.
func (m *model) emit(text string) {
	if text == "" {
		return
	}
	if !m.split.enabled {
		m.print(text)
		return
	}
	m.addBlock(transcriptBlock{kind: blockText, raw: text})
}

func (m *model) emitUser(text string) {
	if !m.split.enabled {
		m.print(render.User(text, m.width))
		return
	}
	m.addBlock(transcriptBlock{kind: blockUser, raw: text})
}

func (m *model) emitToolCall(tool string, args json.RawMessage) {
	if !m.split.enabled {
		m.print("\n" + render.ToolCall(tool, args, m.width))
		return
	}
	m.addBlock(transcriptBlock{kind: blockToolCall, tool: tool, args: args})
}

func (m *model) emitToolResult(tool string, args json.RawMessage, text string, failed bool) {
	if !m.split.enabled {
		m.print(render.ToolResult(tool, args, text, failed, m.width))
		return
	}
	m.addBlock(transcriptBlock{kind: blockToolResult, tool: tool, args: args, raw: text, failed: failed})
}

// appendAnswer updates the streaming assistant block in place so a resize can
// re-render it from the Markdown source.
func (m *model) appendAnswer(text string) {
	if !m.turn.inText {
		m.addBlock(transcriptBlock{kind: blockAssistant, raw: text})
		m.turn.inText = true
	} else if n := len(m.split.transcript); n > 0 && m.split.transcript[n-1].kind == blockAssistant {
		m.split.transcript[n-1].raw += text
		m.syncViewport()
		return
	} else {
		m.addBlock(transcriptBlock{kind: blockAssistant, raw: text})
		m.turn.inText = true
	}
}

func (m *model) finishAnswer() {
	if !m.turn.inText {
		return
	}
	if n := len(m.split.transcript); n > 0 && m.split.transcript[n-1].kind == blockAssistant {
		raw := m.split.transcript[n-1].raw
		m.split.lastAnswer = render.Sanitize(raw)
		width := max(m.split.viewport.Width, 20)
		m.split.lastRendered = strings.Join(renderAssistant(raw, width), "\n")
	}
	m.turn.inText = false
}

func (m *model) addBlock(block transcriptBlock) {
	m.split.transcript = append(m.split.transcript, block)
	m.trimTranscript()
	m.syncViewport()
}

func (m *model) trimTranscript() {
	total := 0
	for _, block := range m.split.transcript {
		total += len(block.render(m.split.viewport.Width))
	}
	for total > maxTranscript && len(m.split.transcript) > 1 {
		total -= len(m.split.transcript[0].render(m.split.viewport.Width))
		m.split.transcript = m.split.transcript[1:]
	}
}

func (m *model) transcriptLines(width int) []string {
	var lines []string
	for _, block := range m.split.transcript {
		lines = append(lines, block.render(width)...)
	}
	return lines
}

// --- view ---------------------------------------------------------------

func (m *model) syncViewport() {
	if !m.split.enabled {
		return
	}
	showSidebar := m.sidebarVisible()
	width, height := SplitViewportSize(m.width, m.height, m.input.Height(), m.footerHeight(), showSidebar)
	m.split.viewport.Width, m.split.viewport.Height = width, height
	content := m.splitContent(width)
	m.split.viewport.SetContent(strings.Join(content, "\n"))
	if m.split.autoScroll || m.dialog != nil {
		m.split.viewport.GotoBottom()
	}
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
		lines = append(lines, "", theme.Styles.EarBold.Render(spinnerFrames[m.turn.frame%len(spinnerFrames)]+" "+status)+theme.Styles.Fur.Render(" "+suffix))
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
		side := strings.Split(renderSidebar(m.split.side, m.git, m.turn.usage, sidebarContentW, viewportHeight), "\n")
		body = lipgloss.JoinHorizontal(lipgloss.Top, body, box(side, sidebarWidth, middle, "repo", theme.Rim))
	}
	body = fitHeight(body, middle)

	input := m.splitInput()
	footer := m.splitFooter()
	out := []string{m.splitStatusBar(), body}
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
	for _, line := range m.dialog.preview {
		add("┆ " + line)
	}
	add("")

	if _, destructive := dialogDestructive(m.dialog.req); destructive {
		add(theme.Styles.Honey.Render("! destructive: type the branch name to continue"))
		add("branch: " + m.dialog.confirmInput + "▏")
	}

	for i, option := range dialogOptions(name) {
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

// --- scrolling ----------------------------------------------------------

func (m *model) scrollPage(direction int) {
	if !m.split.enabled {
		return
	}
	if direction < 0 {
		m.split.viewport.PageUp()
		m.split.autoScroll = false
	} else {
		m.split.viewport.PageDown()
		m.split.autoScroll = m.split.viewport.AtBottom()
	}
	m.syncViewport()
}

func (m *model) scrollLine(direction int) {
	if !m.split.enabled {
		return
	}
	if direction < 0 {
		m.split.viewport.ScrollUp(1)
		m.split.autoScroll = false
	} else {
		m.split.viewport.ScrollDown(1)
		m.split.autoScroll = m.split.viewport.AtBottom()
	}
}

func (m *model) scrollEnd() {
	if !m.split.enabled {
		return
	}
	m.split.viewport.GotoBottom()
	m.split.autoScroll = true
}

func (m *model) scrollSidebar(delta int) {
	m.split.side.offset = max(m.split.side.offset+delta, 0)
	maxOffset := max(len(sidebarSections(m.split.side, m.git, m.turn.usage, sidebarContentW))-(m.middleHeight()-2), 0)
	if m.split.side.offset > maxOffset {
		m.split.side.offset = maxOffset
	}
}

func (m *model) handleMouse(msg tea.MouseMsg) tea.Cmd {
	if !m.split.enabled {
		return nil
	}
	if msg.Action != tea.MouseActionPress {
		return nil
	}
	delta := 0
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		delta = -3
	case tea.MouseButtonWheelDown:
		delta = 3
	default:
		return nil
	}
	if m.sidebarVisible() && msg.X >= m.width-sidebarWidth {
		m.scrollSidebar(delta)
		return nil
	}
	if delta < 0 {
		m.split.viewport.ScrollUp(-delta)
		m.split.autoScroll = false
	} else {
		m.split.viewport.ScrollDown(delta)
		m.split.autoScroll = m.split.viewport.AtBottom()
	}
	return nil
}

// --- plan ---------------------------------------------------------------

func (m *model) planCall(tool string, args json.RawMessage) {
	action := ""
	if tool == "git_ops" {
		action = render.GitOpsAction(args)
		m.split.pendingAction = action
	} else {
		m.split.pendingAction = ""
	}
	switch {
	case tool == "git_ops" && action == "analyze_diff":
		m.setPlan("analyze diff", planNow)
	case tool == "git_ops" && action == "semantic_commit", tool == "git_commit":
		m.markFirstNow("commit ")
	case tool == "git_push":
		m.markFirstNow("push ")
	}
}

func (m *model) planResult(tool, text string, failed bool) {
	action := ""
	if tool == "git_ops" {
		action = m.split.pendingAction
		m.split.pendingAction = ""
	}
	switch {
	case tool == "git_ops" && action == "analyze_diff":
		m.setState("analyze diff", resultState(failed))
	case tool == "git_ops" && action == "semantic_commit", tool == "git_commit":
		m.finishFirstNow("commit ", resultState(failed))
	case tool == "git_ops" && action == "split_commits":
		if !failed {
			m.loadSplitPlan(text)
		}
	case tool == "git_push":
		m.finishFirstNow("push ", resultState(failed))
	}
}

func resultState(failed bool) planState {
	if failed {
		return planFailed
	}
	return planDone
}

func (m *model) setPlan(text string, state planState) {
	for i := range m.split.side.plan {
		if m.split.side.plan[i].Text == text {
			m.split.side.plan[i].State = state
			return
		}
	}
	m.split.side.plan = append(m.split.side.plan, planItem{Text: text, State: state})
}

func (m *model) setState(prefix string, state planState) {
	for i := range m.split.side.plan {
		if m.split.side.plan[i].Text == prefix {
			m.split.side.plan[i].State = state
			return
		}
	}
}

func (m *model) markFirstNow(prefix string) {
	for i := range m.split.side.plan {
		if m.split.side.plan[i].State == planTodo && strings.HasPrefix(m.split.side.plan[i].Text, prefix) {
			m.split.side.plan[i].State = planNow
			return
		}
	}
}

func (m *model) finishFirstNow(prefix string, state planState) {
	for i := range m.split.side.plan {
		if m.split.side.plan[i].State == planNow && strings.HasPrefix(m.split.side.plan[i].Text, prefix) {
			m.split.side.plan[i].State = state
			return
		}
	}
}

// loadSplitPlan replaces the commit queue after split_commits succeeds.
func (m *model) loadSplitPlan(text string) {
	kept := make([]planItem, 0, len(m.split.side.plan))
	for _, item := range m.split.side.plan {
		if item.Text == "analyze diff" {
			kept = append(kept, item)
		}
	}
	var commits []string
	for _, line := range strings.Split(render.Sanitize(text), "\n") {
		if match := splitCommitPattern.FindStringSubmatch(strings.TrimSpace(line)); match != nil {
			commits = append(commits, strings.TrimSpace(match[1]))
		}
	}
	if len(commits) == 0 {
		return
	}
	for i, commit := range commits {
		kept = append(kept, planItem{Text: fmt.Sprintf("commit %d/%d %s", i+1, len(commits), commit), State: planTodo})
	}
	branch := render.Sanitize(m.git.branch)
	if branch == "" {
		branch = "branch"
	}
	kept = append(kept, planItem{Text: "push " + branch, State: planTodo})
	m.split.side.plan = kept
}

func (m *model) clearFinishedPlan() {
	if len(m.split.side.plan) == 0 {
		return
	}
	for _, item := range m.split.side.plan {
		if item.State != planDone && item.State != planFailed {
			return
		}
	}
	m.split.side.plan = nil
	m.split.side.offset = 0
}
