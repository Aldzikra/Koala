package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/version"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/logger"
)

const diffContext = 3

var (
	spinnerFrames = []string{"[=    ]", "[ =   ]", "[  =  ]", "[   = ]", "[    =]", "[   = ]", "[  =  ]", "[ =   ]"}
	userStyle     = lipgloss.NewStyle().Background(lipgloss.Color("#2A2D33")).Foreground(text)
	addLineStyle  = lipgloss.NewStyle().Background(lipgloss.Color("#1F3A2C")).Foreground(sprout)
	delLineStyle  = lipgloss.NewStyle().Background(lipgloss.Color("#3A1F1F")).Foreground(ember)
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
	if m.away {
		return ""
	}
	if m.split {
		return m.viewSplit()
	}
	var out []string
	if m.working() {
		if partial := m.md.Preview(); partial != "" {
			if m.inText {
				out = append(out, partial)
			} else {
				out = append(out, "", earB.Render("koala ›")+" "+strings.TrimPrefix(partial, "  "))
			}
		}
		spinner := spinnerFrames[m.frame%len(spinnerFrames)]
		status := "thinking…"
		suffix := fmt.Sprintf("(%ds · esc to interrupt)", int(time.Since(m.started).Seconds()))
		if m.status != nil {
			status = m.status.Text(time.Now())
			if m.status.phase == phaseWaiting {
				suffix = "(waiting for you)"
			}
		}
		out = append(out, "", earB.Render(spinner+" "+status)+furS.Render(" "+suffix))
	}
	for _, queued := range m.queue {
		first, _, _ := strings.Cut(queued, "\n")
		out = append(out, furS.Render(ansi.Truncate("  … "+sanitize(first)+" (queued)", m.width-1, "…")))
	}
	out = append(out, "")
	out = append(out, m.statusBar())

	if m.dialog != nil {
		out = append(out, m.viewDialog()...)
	} else {
		borderColor := ear
		if m.working() {
			borderColor = fur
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

// statusBar renders the one-line nose strip above the input panel. It only
// reads state; git is refreshed asynchronously by loadGit.
func (m *model) statusBar() string {
	segments := []string{"koala"}
	if m.git.isRepo {
		branch := sanitize(m.git.branch)
		if branch == "" {
			branch = "detached"
		}
		segments = append(segments, fmt.Sprintf("%s +%d ~%d -%d", branch, m.git.staged, m.git.modified, m.git.deleted))
	}
	if m.width >= 60 {
		if model := sanitize(m.app.Cfg.Active().Model); model != "" {
			segments = append(segments, model)
		}
		segments = append(segments, formatTokens(m.usage.InputTokens+m.usage.OutputTokens)+" tok")
	}
	segments = append(segments, map[permissionMode]string{
		modeAsk: "ask", modeEdits: "edits", modePlan: "plan", modeAll: "all",
	}[m.mode])

	line := " " + strings.Join(segments, " │ ") + " "
	line = ansi.Truncate(line, max(m.width, 1), "…")
	if width := lipgloss.Width(line); width < m.width {
		line += strings.Repeat(" ", m.width-width)
	}
	return noseBar.Render(line)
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
	width := max(min(m.width, 96), 40)
	inner := width - 2
	out := []string{
		earS.Render("┌┄ ") + earB.Render("permission") +
			earS.Render(" "+strings.Repeat("┄", max(inner-13, 0))+"┐"),
	}
	add := func(text string) {
		content := " " + text
		if lipgloss.Width(content) > inner {
			content = " " + ansi.Truncate(text, inner-1, "…")
		}
		pad := inner - lipgloss.Width(content)
		out = append(out, earS.Render("┆")+content+strings.Repeat(" ", max(pad, 0))+earS.Render("┆"))
	}

	name := m.dialog.req.tool
	add("koala wants to run " + barkS.Render("["+toolCategory(name, m.dialog.req.args)+"]") + " " + bold.Render(toolLabel(name, m.dialog.req.args)))
	for _, line := range m.dialog.preview {
		add(line)
	}
	add("")

	if _, destructive := dialogDestructive(m.dialog.req); destructive {
		add(honeyS.Render("! destructive: type the branch name to continue"))
		add("branch: " + m.dialog.confirmInput + "▏")
	}

	for i, option := range dialogOptions(name) {
		enabled := i != 0 || !m.destructiveBlocked()
		line := option
		switch {
		case i == m.dialog.cursor && enabled:
			add(noseBar.Render(" " + line + " "))
			continue
		case i == m.dialog.cursor:
			line = furS.Render(line + " (type the branch name)")
		case !enabled:
			line = furS.Render(line)
		}
		add("  " + line)
	}
	add(furS.Render("↑↓ select · enter confirm · esc cancel"))
	out = append(out, earS.Render("└"+strings.Repeat("┄", max(inner, 0))+"┘"))
	return out
}

// dialogDestructive reports the branch that must be typed before a destructive
// git_ops action can run.
func dialogDestructive(req confirmRequest) (string, bool) {
	var in struct {
		Action      string `json:"action"`
		Sub         string `json:"sub"`
		Name        string `json:"name"`
		ConfirmText string `json:"confirm_text"`
	}
	if err := json.Unmarshal(req.args, &in); err != nil {
		return "", false
	}
	if strings.TrimSpace(in.Action) != "branch" || strings.TrimSpace(in.Sub) != "delete" ||
		strings.TrimSpace(in.ConfirmText) == "" {
		return "", false
	}
	return strings.TrimSpace(in.Name), true
}

func (m *model) destructiveBlocked() bool {
	branch, destructive := dialogDestructive(m.dialog.req)
	return destructive && m.dialog.confirmInput != branch
}

func (m *model) viewFooter() []string {
	switch {
	case m.searching:
		return []string{"  " + barkS.Render("search history: ") + m.query + "▏" + furS.Render("  ctrl+r older · enter accept · esc cancel")}
	case len(m.menu) > 0:
		// Keep the highlighted row visible in a window of maxMenuRows.
		start := max(0, min(m.menuCursor-maxMenuRows+1, len(m.menu)-maxMenuRows))
		var out []string
		for i := start; i < min(start+maxMenuRows, len(m.menu)); i++ {
			item := m.menu[i]
			line := ansi.Truncate(fmt.Sprintf("  %-14s %s", item.value, item.help), m.width-1, "…")
			if i == m.menuCursor {
				out = append(out, noseBar.Render(line))
			} else {
				out = append(out, furS.Render(line))
			}
		}
		return out
	case m.showHelp:
		var out []string
		for _, row := range shortcuts {
			out = append(out, furS.Render(ansi.Truncate(fmt.Sprintf("  %-38s %s", row[0], row[1]), m.width-1, "…")))
		}
		return out
	}

	left := furS.Render("  ? help · / commands · @ files · shift+tab mode")
	if m.hint == "" {
		return []string{left}
	}
	right := furS.Render(m.hint)
	gap := m.width - 2 - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return []string{left}
	}
	return []string{left + strings.Repeat(" ", gap) + right}
}

func (m *model) renderPermissions() string {
	name := map[permissionMode]string{
		modeAsk: "ask before changes", modeEdits: "accept edits", modePlan: "plan (read-only)", modeAll: "allow all",
	}[m.mode]
	var tools []string
	for tool := range m.allowed {
		tools = append(tools, toolTitle(tool))
	}
	sort.Strings(tools)
	list := strings.Join(tools, ", ")
	if list == "" {
		list = "none"
	}
	return "  └─ mode: " + name + "\n     always allowed: " + list +
		"\n     " + furS.Render("lasts until you exit · /permissions reset to ask again")
}

// --- scrollback ---------------------------------------------------------

func renderWelcome(ctx context.Context, application *app) string {
	location := "not a git repo"
	if branch, err := git.New(application.repoRoot).CurrentBranch(ctx); err == nil && branch != "" {
		location = filepath.Base(application.repoRoot) + " on " + branch
	}
	face := mascot()
	room := max(termWidth()-lipgloss.Width(face[0])-6, 20)
	text := []string{
		earB.Render("koala") + earB.Render("  v"+strings.TrimPrefix(version.Version, "v")),
		furS.Render(sanitize(application.Cfg.Active().Name) + " · " + sanitize(application.Cfg.Active().Model)),
		furS.Render(ansi.Truncate(sanitize(location), room, "…")),
	}
	lines := make([]string, max(len(face), len(text)))
	for i := range lines {
		left := strings.Repeat(" ", lipgloss.Width(face[0]))
		if i < len(face) {
			left = face[i]
		}
		right := ""
		if i < len(text) {
			right = "   " + text[i]
		}
		lines[i] = strings.TrimRight(" "+left+right, " ")
	}
	return strings.Join(lines, "\n")
}

func renderUser(text string, width int) string {
	wrapped := ansi.Wrap(sanitize(text), max(width-4, 20), "")
	lines := strings.Split(wrapped, "\n")
	out := make([]string, 0, len(lines)+1)
	out = append(out, furS.Render("you ›"))
	for _, line := range lines {
		out = append(out, userStyle.Render(" "+line+" "))
	}
	return "\n" + strings.Join(out, "\n")
}

// toolTitle turns git_commit into "Git Commit".
func toolTitle(name string) string {
	words := strings.Split(sanitize(name), "_")
	for i, word := range words {
		if word != "" {
			words[i] = strings.ToUpper(word[:1]) + word[1:]
		}
	}
	return strings.Join(words, " ")
}

// toolCategory maps a tool to the label shown on its tree branch.
func toolCategory(name string, args json.RawMessage) string {
	switch name {
	case "read_file", "list_dir", "grep":
		return "read"
	case "write_file":
		return "write"
	case "readme_generate":
		var in struct {
			Mode string `json:"mode"`
		}
		_ = json.Unmarshal(args, &in)
		if strings.TrimSpace(in.Mode) == "write" {
			return "write"
		}
		return "read"
	}
	if name == "git_ops" || strings.HasPrefix(name, "git_") {
		return "git"
	}
	return "tool"
}

// toolLabel is the bold name shown after the category label.
func toolLabel(name string, args json.RawMessage) string {
	switch name {
	case "read_file", "write_file":
		var in struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(args, &in)
		if path := strings.TrimSpace(in.Path); path != "" {
			return sanitize(path)
		}
		return toolTitle(name)
	case "list_dir":
		var in struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(args, &in)
		if path := strings.TrimSpace(in.Path); path != "" {
			return sanitize(path)
		}
		return "."
	case "grep":
		var in struct {
			Pattern string `json:"pattern"`
		}
		_ = json.Unmarshal(args, &in)
		if pattern := strings.TrimSpace(in.Pattern); pattern != "" {
			return sanitize(pattern)
		}
		return toolTitle(name)
	case "readme_generate":
		var in struct {
			Mode       string `json:"mode"`
			OutputPath string `json:"output_path"`
		}
		_ = json.Unmarshal(args, &in)
		mode := strings.TrimSpace(in.Mode)
		if mode == "" {
			mode = "scan"
		}
		if mode == "write" {
			if path := strings.TrimSpace(in.OutputPath); path != "" {
				return sanitize("readme write " + path)
			}
			return "readme write"
		}
		return "readme scan"
	case "git_ops":
		var in struct {
			Action string `json:"action"`
			Sub    string `json:"sub"`
		}
		_ = json.Unmarshal(args, &in)
		label := "ops " + strings.TrimSpace(in.Action)
		if sub := strings.TrimSpace(in.Sub); sub != "" {
			label += " " + sub
		}
		return sanitize(strings.TrimSpace(label))
	}
	if strings.HasPrefix(name, "git_") {
		return sanitize(strings.TrimPrefix(name, "git_"))
	}
	return toolTitle(name)
}

// toolArgsSummary is the compact furS suffix that keeps the call scannable.
func toolArgsSummary(name string, args json.RawMessage) string {
	var all map[string]any
	if err := json.Unmarshal(args, &all); err != nil {
		return ""
	}
	skip := map[string]bool{"content": true}
	switch name {
	case "read_file", "write_file":
		skip["path"] = true
	case "list_dir":
		skip["path"] = true
	case "grep":
		skip["pattern"] = true
	case "readme_generate":
		skip["mode"] = true
		skip["output_path"] = true
	case "git_ops":
		skip["action"] = true
		skip["sub"] = true
	}
	keys := make([]string, 0, len(all))
	for key := range all {
		if !skip[key] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	var parts []string
	for _, key := range keys {
		value := fmt.Sprint(all[key])
		if list, ok := all[key].([]any); ok {
			items := make([]string, len(list))
			for i, item := range list {
				items[i] = fmt.Sprint(item)
			}
			value = strings.Join(items, ", ")
		}
		parts = append(parts, sanitize(key+": "+value))
	}
	return ansi.Truncate(strings.Join(parts, "  "), 48, "…")
}

// activityColor is the accent of a tool's category.
func activityColor(category string) lipgloss.Color {
	switch category {
	case "read":
		return sky
	case "write":
		return honey
	case "git":
		return lavender
	}
	return fur
}

func renderToolCall(name string, args json.RawMessage, width int) string {
	accent := lipgloss.NewStyle().Foreground(activityColor(toolCategory(name, args)))
	line := accent.Render("├─ ") + accent.Bold(true).Render("["+toolCategory(name, args)+"]") + " " + bold.Render(toolLabel(name, args))
	if summary := toolArgsSummary(name, args); summary != "" {
		line += "  " + furS.Render(summary)
	}
	return ansi.Truncate(line, max(width-1, 20), "…")
}

func renderToolResult(text string, failed bool, width int) string {
	return renderToolResultFor("", nil, text, failed, width)
}

// resultLineStyle colours one line of tool output by what it looks like:
// diff additions and removals, hunk headers, and git status codes.
func resultLineStyle(line string) lipgloss.Style {
	plain := lipgloss.NewStyle().Foreground(shade)
	trimmed := strings.TrimLeft(line, " ")
	switch {
	case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
		return plain.Bold(true)
	case strings.HasPrefix(line, "+"):
		return sproutS
	case strings.HasPrefix(line, "-"):
		return emberS
	case strings.HasPrefix(line, "@@"):
		return barkS
	case strings.HasPrefix(trimmed, "✓"):
		return sproutS
	case strings.HasPrefix(trimmed, "?? ") || strings.HasPrefix(trimmed, "A "):
		return sproutS
	case strings.HasPrefix(trimmed, "D "):
		return emberS
	case strings.HasPrefix(trimmed, "M ") || strings.HasPrefix(trimmed, "R "):
		return honeyS
	}
	return plain
}

func renderToolResultFor(tool string, args json.RawMessage, text string, failed bool, width int) string {
	accent := lipgloss.NewStyle().Foreground(activityColor(toolCategory(tool, args)))
	if tool == "" {
		accent = furS
	}
	lines := strings.Split(strings.TrimSpace(sanitize(text)), "\n")
	if len(lines) == 1 && lines[0] == "" {
		lines = nil
	}
	extra := 0
	if len(lines) > 3 {
		extra = len(lines) - 3
		lines = lines[:3]
	}
	out := make([]string, 0, len(lines)+1)
	for _, line := range lines {
		cut := ansi.Truncate(line, max(width-6, 10), "…")
		if failed {
			out = append(out, accent.Render("│")+emberS.Render("  ✗ "+cut))
			continue
		}
		out = append(out, accent.Render("│")+"    "+resultLineStyle(cut).Render(cut))
	}
	if extra > 0 {
		out = append(out, accent.Render("│")+furS.Render(fmt.Sprintf("    … +%d lines (ctrl+o)", extra)))
	}
	if len(out) == 0 && failed {
		out = append(out, emberS.Render("│  ✗ failed"))
	}
	return strings.Join(out, "\n")
}

func renderFullOutput(text string) string {
	text = strings.TrimSpace(sanitize(logger.RedactString(text)))
	return furS.Render("│    full output") + "\n" + text
}

func errorLine(message string) string {
	line := emberS.Render("✗ " + sanitize(logger.RedactString(message)))
	if mentionsKey(message) {
		line += "\n     " + furS.Render("to replace the key: /auth")
	}
	return line
}

func renderHelp() string {
	var sb strings.Builder
	for _, command := range commands {
		_, _ = fmt.Fprintf(&sb, "  %s %s\n", earB.Render(fmt.Sprintf("%-14s", command.value)), furS.Render(command.help))
	}
	sb.WriteString("\n")
	for _, row := range shortcuts {
		sb.WriteString(furS.Render(fmt.Sprintf("  %-38s %s", row[0], row[1])) + "\n")
	}
	sb.WriteString("\n" + furS.Render("  API keys are saved once for every project; change them with /auth") + "\n")
	return strings.TrimSuffix(sb.String(), "\n")
}

// previewLines shows everything a tool is about to do, without the outer
// vertical gutter so dialogs can place it inside their own card.
func previewLines(ctx context.Context, application *app, name string, args json.RawMessage, width int) []string {
	lines := confirmLines(name, args)
	if len(lines) == 0 && (name == "git_push" || name == "git_pull") {
		lines = []string{"current branch · default remote"}
	}
	if name == "git_push" {
		var in struct {
			Branch string `json:"branch"`
		}
		_ = json.Unmarshal(args, &in)
		branch := strings.TrimSpace(in.Branch)
		if branch == "" {
			if current, err := git.New(application.repoRoot).CurrentBranch(ctx); err == nil {
				branch = current
			}
		}
		if branch != "" && isProtectedBranch(branch) && !containsLine(lines, "! protected branch") {
			lines = append(lines, "! protected branch")
		}
	}

	var out []string
	for _, line := range lines {
		for _, wrapped := range strings.Split(ansi.Wrap(line, max(width, 20), ""), "\n") {
			if strings.HasPrefix(strings.TrimSpace(wrapped), "! ") {
				out = append(out, honeyS.Render(wrapped))
			} else {
				out = append(out, wrapped)
			}
		}
	}

	switch name {
	case "write_file":
		var in struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		_ = json.Unmarshal(args, &in)
		out = append(out, "")
		old, err := application.repo.ReadFile(ctx, application.repoRoot, in.Path)
		if err != nil || old.Truncated {
			old.Content = ""
			out = append(out, furS.Render("full new content:"))
		}
		out = append(out, lineDiff(old.Content, in.Content)...)
	case "readme_generate":
		var in struct {
			Mode       string `json:"mode"`
			OutputPath string `json:"output_path"`
			Content    string `json:"content"`
		}
		_ = json.Unmarshal(args, &in)
		if in.Mode == "write" {
			outputPath := strings.TrimSpace(in.OutputPath)
			if outputPath == "" {
				outputPath = "README.md"
			}
			out = append(out, "")
			old, err := application.repo.ReadFile(ctx, application.repoRoot, outputPath)
			if err != nil || old.Truncated {
				old.Content = ""
				out = append(out, furS.Render("full new content:"))
			}
			out = append(out, lineDiff(old.Content, in.Content)...)
		}
	case "stage_hunks", "unstage":
		if patch := previewPatch(ctx, application, name, args); patch != "" {
			out = append(out, "")
			out = append(out, renderUnifiedDiff(patch, width)...)
		}
	}
	return out
}

// previewPatch fetches the hunks a staging action would move.
func previewPatch(ctx context.Context, application *app, name string, args json.RawMessage) string {
	var in struct {
		Path        string `json:"path"`
		HunkIndexes []int  `json:"hunk_indexes"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return ""
	}
	path := strings.TrimSpace(in.Path)
	if path == "" {
		return ""
	}
	staged := name == "unstage"
	client := git.New(application.repoRoot)
	if len(in.HunkIndexes) == 0 {
		patch, err := client.DiffFile(ctx, path, staged)
		if err != nil {
			return ""
		}
		return patch
	}
	hunks, err := client.Hunks(ctx, path, staged)
	if err != nil {
		return ""
	}
	selected := make(map[int]bool, len(in.HunkIndexes))
	for _, index := range in.HunkIndexes {
		selected[index] = true
	}
	var sb strings.Builder
	for _, hunk := range hunks {
		if selected[hunk.Index] {
			sb.WriteString(hunk.Patch)
		}
	}
	return sb.String()
}

func renderPreview(ctx context.Context, application *app, name string, args json.RawMessage, width int) string {
	body := strings.Join(previewLines(ctx, application, name, args, max(width-6, 20)), "\n")
	return "  " + furS.Render("│ ") + strings.ReplaceAll(body, "\n", "\n  "+furS.Render("│ "))
}

func containsLine(lines []string, want string) bool {
	for _, line := range lines {
		if strings.TrimSpace(line) == want {
			return true
		}
	}
	return false
}

// lineDiff shows the changed region between two texts.
// ponytail: one hunk from first to last change; use go-diff if edits far apart
// become noisy.
func lineDiff(before, after string) []string {
	split := func(text string) []string {
		if text == "" {
			return nil
		}
		return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	a, b := split(before), split(after)
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	endA, endB := len(a), len(b)
	for endA > start && endB > start && a[endA-1] == b[endB-1] {
		endA--
		endB--
	}
	var out []string
	for i := max(0, start-diffContext); i < start; i++ {
		out = append(out, diffContextLine(i+1, a[i]))
	}
	for i := start; i < endA; i++ {
		out = append(out, diffDeletedLine(i+1, a[i]))
	}
	for i := start; i < endB; i++ {
		out = append(out, diffAddedLine(i+1, b[i]))
	}
	for i := endB; i < min(endB+diffContext, len(b)); i++ {
		out = append(out, diffContextLine(i+1, b[i]))
	}
	if start == endA && start == endB {
		out = append(out, furS.Render("(no line changes)"))
	}
	return out
}

func diffGutter(line int) string {
	return furS.Render(fmt.Sprintf("%4d", line)) + furS.Render("│")
}

func diffContextLine(line int, text string) string {
	return diffGutter(line) + furS.Render(" "+sanitize(text))
}

func diffAddedLine(line int, text string) string {
	return diffGutter(line) + addLineStyle.Render("+"+sanitize(text))
}

func diffDeletedLine(line int, text string) string {
	return diffGutter(line) + delLineStyle.Render("-"+sanitize(text))
}

var hunkRangePattern = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

// renderUnifiedDiff renders a unified patch with colored gutters. It keeps the
// hunk headers and content lines and drops file metadata.
func renderUnifiedDiff(patch string, width int) []string {
	limit := max(width-10, 10)
	oldLine, newLine := 0, 0
	var out []string
	for _, raw := range strings.Split(sanitize(strings.TrimSuffix(patch, "\n")), "\n") {
		switch {
		case strings.HasPrefix(raw, "@@"):
			if match := hunkRangePattern.FindStringSubmatch(raw); match != nil {
				oldLine = atoi(match[1])
				newLine = atoi(match[2])
			}
			out = append(out, barkS.Render(ansi.Truncate(raw, limit, "…")))
		case strings.HasPrefix(raw, "+++"), strings.HasPrefix(raw, "---"),
			strings.HasPrefix(raw, "diff --git"), strings.HasPrefix(raw, "index "),
			strings.HasPrefix(raw, "new file mode"), strings.HasPrefix(raw, "deleted file mode"),
			strings.HasPrefix(raw, "similarity index"), strings.HasPrefix(raw, "rename "),
			strings.HasPrefix(raw, `\ No newline`):
			continue
		case strings.HasPrefix(raw, "+"):
			out = append(out, diffGutter(newLine)+addLineStyle.Render(ansi.Truncate(raw, limit, "…")))
			newLine++
		case strings.HasPrefix(raw, "-"):
			out = append(out, diffGutter(oldLine)+delLineStyle.Render(ansi.Truncate(raw, limit, "…")))
			oldLine++
		case strings.HasPrefix(raw, " "):
			out = append(out, diffGutter(newLine)+furS.Render(" "+ansi.Truncate(strings.TrimPrefix(raw, " "), limit, "…")))
			oldLine++
			newLine++
		}
	}
	return out
}

func atoi(text string) int {
	value := 0
	for _, r := range text {
		if r < '0' || r > '9' {
			break
		}
		value = value*10 + int(r-'0')
	}
	return value
}
