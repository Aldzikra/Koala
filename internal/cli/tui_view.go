package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	spinnerFrames = []string{"·", "✢", "✳", "✶", "✻", "✽", "✻", "✶", "✳", "✢"}
	userStyle     = lipgloss.NewStyle().Background(lipgloss.Color("#373737")).Foreground(lipgloss.Color("#FFFFFF"))
)

var shortcuts = [][2]string{
	{"/ commands", "@ file paths"},
	{"tab complete, or use the suggestion", ""},
	{"↑ ↓ history", "ctrl+r search history"},
	{"esc interrupt", "esc esc clear input"},
	{"shift+tab cycle mode", "ctrl+o full tool output"},
	{"alt+enter, ctrl+j, \\+enter newline", "ctrl+l redraw"},
	{"ctrl+a ctrl+e line start, end", "alt+← alt+→ word left, right"},
	{"ctrl+u ctrl+k ctrl+w delete", "ctrl+y paste deleted"},
	{"ctrl+_ undo", "ctrl+z suspend"},
	{"ctrl+c ctrl+c exit", "ctrl+d ctrl+d exit"},
}

func (m *model) View() string {
	if m.away {
		return ""
	}
	var out []string
	if m.working() && m.dialog == nil {
		if partial := m.md.Preview(); partial != "" {
			if m.inText {
				out = append(out, partial)
			} else {
				out = append(out, "", "● "+strings.TrimPrefix(partial, "  "))
			}
		}
		spinner := spinnerFrames[m.frame%len(spinnerFrames)]
		status := "Munching…"
		if m.interrupted {
			status = "Stopping…"
		}
		out = append(out, "", brassB.Render(spinner+" "+status)+
			mutedS.Render(fmt.Sprintf(" (%ds · esc to interrupt)", int(time.Since(m.started).Seconds()))))
	}
	for _, queued := range m.queue {
		first, _, _ := strings.Cut(queued, "\n")
		out = append(out, mutedS.Render(ansi.Truncate("  ❯ "+sanitize(first)+" (queued)", m.width-1, "…")))
	}
	out = append(out, "")

	if m.dialog != nil {
		out = append(out, m.viewDialog()...)
	} else {
		rule := mutedS.Render(strings.Repeat("─", max(m.width-1, 1)))
		out = append(out, rule, m.input.View(), rule)
		out = append(out, m.viewFooter()...)
	}
	return strings.Join(out, "\n")
}

func (m *model) viewDialog() []string {
	out := []string{
		brassB.Render(strings.Repeat("─", max(m.width-1, 1))),
		" " + bold.Render(fmt.Sprintf("Allow Koala to run %s?", toolTitle(m.dialog.req.tool))),
	}
	for i, option := range dialogOptions(m.dialog.req.tool) {
		line := fmt.Sprintf("%d. %s", i+1, option)
		if i == m.dialog.cursor {
			out = append(out, brassB.Render(" ❯ "+line))
		} else {
			out = append(out, "   "+line)
		}
	}
	return append(out, "", mutedS.Render(" ↑↓ select · enter confirm · esc cancel"))
}

func (m *model) viewFooter() []string {
	switch {
	case m.searching:
		return []string{"  " + tealS.Render("search history: ") + m.query + "▏" + mutedS.Render("  ctrl+r older · enter accept · esc cancel")}
	case len(m.menu) > 0:
		// Keep the highlighted row visible in a window of maxMenuRows.
		start := max(0, min(m.menuCursor-maxMenuRows+1, len(m.menu)-maxMenuRows))
		var out []string
		for i := start; i < min(start+maxMenuRows, len(m.menu)); i++ {
			item := m.menu[i]
			line := ansi.Truncate(fmt.Sprintf("  %-14s %s", item.value, item.help), m.width-1, "…")
			if i == m.menuCursor {
				out = append(out, brassB.Render(line))
			} else {
				out = append(out, mutedS.Render(line))
			}
		}
		return out
	case m.showHelp:
		var out []string
		for _, row := range shortcuts {
			out = append(out, mutedS.Render(ansi.Truncate(fmt.Sprintf("  %-38s %s", row[0], row[1]), m.width-1, "…")))
		}
		return out
	}

	left := mutedS.Render("  ? for shortcuts")
	switch m.mode {
	case modeEdits:
		left = tealS.Render("  ▸▸ accept edits on") + mutedS.Render(" (shift+tab to cycle)")
	case modePlan:
		left = greenS.Render("  ⏸ plan mode on") + mutedS.Render(" (read-only · shift+tab to cycle)")
	case modeAll:
		left = redS.Render("  ▸▸ allow all on") + mutedS.Render(" (shift+tab to ask again)")
	}
	if m.hint != "" {
		left = mutedS.Render("  " + m.hint)
	}
	right := m.app.Cfg.Active().Model
	if total := m.usage.InputTokens + m.usage.OutputTokens; total > 0 {
		right = fmt.Sprintf("%d↑ %d↓ · %s", m.usage.InputTokens, m.usage.OutputTokens, right)
	}
	gap := m.width - 2 - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return []string{left}
	}
	return []string{left + strings.Repeat(" ", gap) + mutedS.Render(right)}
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
	return "  ⎿  mode: " + name + "\n     always allowed: " + list +
		"\n     " + mutedS.Render("lasts until you exit · /permissions reset to ask again")
}

// --- scrollback ---------------------------------------------------------

func renderWelcome(ctx context.Context, application *app) string {
	root := application.repoRoot
	path := root
	if home, err := os.UserHomeDir(); err == nil {
		if rel, ok := strings.CutPrefix(root, home+string(filepath.Separator)); ok {
			path = "~/" + filepath.ToSlash(rel)
		}
	}
	client := git.New(root)
	if branch, err := client.CurrentBranch(ctx); err == nil {
		if branch == "" {
			branch = "detached"
		}
		path += " (" + branch + ")"
		if status, statusErr := client.Status(ctx); statusErr == nil && strings.TrimSpace(status) != "" {
			path += fmt.Sprintf(" · %d changed", strings.Count(status, "\n"))
		}
	}
	face := mascot()
	room := max(termWidth()-lipgloss.Width(face[0])-6, 20)
	text := []string{
		bold.Render("Koala") + mutedS.Render(" v"+strings.TrimPrefix(version.Version, "v")),
		mutedS.Render(application.Cfg.Active().Model + " · " + application.Cfg.Active().Name),
		mutedS.Render(ansi.Truncate(path, room, "…")),
	}
	// Center the text beside the face.
	offset := max((len(face)-len(text))/2, 0)
	lines := make([]string, max(len(face), len(text)))
	for i := range lines {
		left := strings.Repeat(" ", lipgloss.Width(face[0]))
		if i < len(face) {
			left = face[i]
		}
		right := ""
		if n := i - offset; n >= 0 && n < len(text) {
			right = "   " + text[n]
		}
		lines[i] = strings.TrimRight(" "+left+right, " ")
	}
	return strings.Join(lines, "\n")
}

func renderUser(text string, width int) string {
	wrapped := ansi.Wrap(sanitize(text), max(width-4, 20), "")
	lines := strings.Split(wrapped, "\n")
	for i, line := range lines {
		prefix := "  "
		if i == 0 {
			prefix = "❯ "
		}
		lines[i] = userStyle.Render(prefix + line + " ")
	}
	return "\n" + strings.Join(lines, "\n")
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

func renderToolCall(name string, args json.RawMessage, width int) string {
	summary := strings.Join(strings.Fields(strings.Join(confirmLines(name, args), " ")), " ")
	summary = ansi.Truncate(summary, max(width-len(name)-6, 10), "…")
	return tealS.Render("●") + " " + bold.Render(toolTitle(name)) + "(" + summary + ")"
}

func renderToolResult(text string, failed bool, width int) string {
	lines := strings.Split(strings.TrimSpace(sanitize(text)), "\n")
	extra := 0
	if len(lines) > 3 {
		extra = len(lines) - 3
		lines = lines[:3]
	}
	style := mutedS
	if failed {
		style = redS
	}
	for i, line := range lines {
		prefix := "     "
		if i == 0 {
			prefix = "  ⎿  "
		}
		lines[i] = mutedS.Render(prefix) + style.Render(ansi.Truncate(line, max(width-7, 10), "…"))
	}
	if extra > 0 {
		lines = append(lines, mutedS.Render(fmt.Sprintf("     … +%d lines (ctrl+o to expand)", extra)))
	}
	return strings.Join(lines, "\n")
}

func renderFullOutput(text string) string {
	text = strings.TrimSpace(sanitize(logger.RedactString(text)))
	return mutedS.Render("  ⎿  full output") + "\n" + text
}

func errorLine(message string) string {
	line := redS.Render("✗ " + sanitize(logger.RedactString(message)))
	if mentionsKey(message) {
		line += "\n     " + mutedS.Render("to replace the key: /auth")
	}
	return line
}

func renderHelp() string {
	var sb strings.Builder
	for _, command := range commands {
		_, _ = fmt.Fprintf(&sb, "  %s %s\n", brassB.Render(fmt.Sprintf("%-14s", command.value)), mutedS.Render(command.help))
	}
	sb.WriteString("\n")
	for _, row := range shortcuts {
		sb.WriteString(mutedS.Render(fmt.Sprintf("  %-38s %s", row[0], row[1])) + "\n")
	}
	sb.WriteString("\n" + mutedS.Render("  API keys are saved once for every project; change them with /auth") + "\n")
	return strings.TrimSuffix(sb.String(), "\n")
}

// renderPreview shows everything a tool is about to do.
func renderPreview(ctx context.Context, application *app, name string, args json.RawMessage, width int) string {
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
	for i, line := range lines {
		lines[i] = ansi.Wrap(line, max(width-6, 20), "")
	}
	if name == "write_file" {
		var in struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		_ = json.Unmarshal(args, &in)
		lines = append(lines, "")
		old, err := application.repo.ReadFile(ctx, application.repoRoot, in.Path)
		if err != nil || old.Truncated {
			old.Content = ""
			lines = append(lines, mutedS.Render("full new content:"))
		}
		lines = append(lines, lineDiff(old.Content, in.Content)...)
	}
	if name == "readme_generate" {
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
			lines = append(lines, "")
			old, err := application.repo.ReadFile(ctx, application.repoRoot, outputPath)
			if err != nil || old.Truncated {
				old.Content = ""
				lines = append(lines, mutedS.Render("full new content:"))
			}
			lines = append(lines, lineDiff(old.Content, in.Content)...)
		}
	}
	body := strings.Join(lines, "\n")
	return "  " + mutedS.Render("│ ") + strings.ReplaceAll(body, "\n", "\n  "+mutedS.Render("│ "))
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
		out = append(out, mutedS.Render(fmt.Sprintf("%4d   %s", i+1, sanitize(a[i]))))
	}
	for i := start; i < endA; i++ {
		out = append(out, redS.Render(fmt.Sprintf("%4d - %s", i+1, sanitize(a[i]))))
	}
	for i := start; i < endB; i++ {
		out = append(out, greenS.Render(fmt.Sprintf("%4d + %s", i+1, sanitize(b[i]))))
	}
	for i := endB; i < min(endB+diffContext, len(b)); i++ {
		out = append(out, mutedS.Render(fmt.Sprintf("%4d   %s", i+1, sanitize(b[i]))))
	}
	if start == endA && start == endB {
		out = append(out, mutedS.Render("(no line changes)"))
	}
	return out
}
