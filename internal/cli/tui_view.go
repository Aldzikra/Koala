package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/internal/version"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/logger"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var spinnerFrames = []string{"[=    ]", "[ =   ]", "[  =  ]", "[   = ]", "[    =]", "[   = ]", "[  =  ]", "[ =   ]"}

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
	if m.turn.away {
		return ""
	}
	if m.split.enabled {
		return m.viewSplit()
	}
	var out []string
	if m.working() {
		if partial := m.turn.md.Preview(); partial != "" {
			if m.turn.inText {
				out = append(out, partial)
			} else {
				out = append(out, "", theme.Styles.EarBold.Render("koala ›")+" "+strings.TrimPrefix(partial, "  "))
			}
		}
		spinner := spinnerFrames[m.turn.frame%len(spinnerFrames)]
		status := "thinking…"
		suffix := fmt.Sprintf("(%ds · esc to interrupt)", int(m.currentTime().Sub(m.turn.started).Seconds()))
		if m.turn.status != nil {
			status = m.turn.status.Text(m.currentTime())
			if m.turn.status.phase == phaseWaiting {
				suffix = "(waiting for you)"
			}
		}
		out = append(out, "", theme.Styles.EarBold.Render(spinner+" "+status)+theme.Styles.Fur.Render(" "+suffix))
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

// statusBar renders the one-line nose strip above the input panel. It only
// reads state; git is refreshed asynchronously by loadGit.
func (m *model) statusBar() string {
	segments := []string{"koala"}
	if m.git.isRepo {
		branch := render.Sanitize(m.git.branch)
		if branch == "" {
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
	width := max(min(m.width, 96), 40)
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
	for _, line := range m.dialog.preview {
		add(line)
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

// dialogDestructive reports the branch that must be typed before a destructive
// git_ops action can run.
func dialogDestructive(req app.ConfirmRequest) (string, bool) {
	var in struct {
		Action      string `json:"action"`
		Sub         string `json:"sub"`
		Name        string `json:"name"`
		ConfirmText string `json:"confirm_text"`
	}
	if err := json.Unmarshal(req.Args, &in); err != nil {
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

func (m *model) renderPermissions() string {
	name := map[permissionMode]string{
		modeAsk: "ask before changes", modeEdits: "accept edits", modePlan: "plan (read-only)", modeAll: "allow all",
	}[m.perm.mode]
	var tools []string
	for tool := range m.perm.allowed {
		tools = append(tools, render.ToolTitle(tool))
	}
	sort.Strings(tools)
	list := strings.Join(tools, ", ")
	if list == "" {
		list = "none"
	}
	return "  └─ mode: " + name + "\n     always allowed: " + list +
		"\n     " + theme.Styles.Fur.Render("lasts until you exit · /permissions reset to ask again")
}

// --- scrollback ---------------------------------------------------------

func renderWelcome(ctx context.Context, application *app.App) string {
	info := render.WelcomeInfo{
		Version:  version.Version,
		Provider: application.Cfg.Active().Name,
		Model:    application.Cfg.Active().Model,
	}
	if branch, err := git.New(application.RepoRoot).CurrentBranch(ctx); err == nil && branch != "" {
		info.Repo = filepath.Base(application.RepoRoot)
		info.Branch = branch
	}
	return render.Welcome(info, termWidth())
}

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

// previewLines reads the current file, then hands the pure rendering to the
// render package. Protected-branch detection for an implicit push branch also
// stays here because it needs the repository.
func previewLines(ctx context.Context, application *app.App, name string, args json.RawMessage, width int) []string {
	oldContent, oldOK := previewData(ctx, application, name, args)
	lines := render.PreviewLines(name, args, oldContent, oldOK, width)
	if name == "git_push" {
		var in struct {
			Branch string `json:"branch"`
		}
		_ = json.Unmarshal(args, &in)
		branch := strings.TrimSpace(in.Branch)
		if branch == "" {
			if current, err := git.New(application.RepoRoot).CurrentBranch(ctx); err == nil {
				branch = current
			}
		}
		if branch != "" && render.IsProtectedBranch(branch) && !strings.Contains(strings.Join(lines, "\n"), "! protected branch") {
			lines = append(lines, theme.Styles.Honey.Render("! protected branch"))
		}
	}
	return lines
}

// previewData reads the old file body for write previews and the patch for
// staging previews.
func previewData(ctx context.Context, application *app.App, name string, args json.RawMessage) (string, bool) {
	var oldContent string
	oldOK := true
	switch name {
	case "write_file":
		var in struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(args, &in)
		old, err := application.Repo.ReadFile(ctx, application.RepoRoot, in.Path)
		oldContent, oldOK = old.Content, err == nil && !old.Truncated
		if !oldOK {
			oldContent = ""
		}
	case "readme_generate":
		var in struct {
			Mode       string `json:"mode"`
			OutputPath string `json:"output_path"`
		}
		_ = json.Unmarshal(args, &in)
		if in.Mode == "write" {
			outputPath := strings.TrimSpace(in.OutputPath)
			if outputPath == "" {
				outputPath = "README.md"
			}
			old, err := application.Repo.ReadFile(ctx, application.RepoRoot, outputPath)
			oldContent, oldOK = old.Content, err == nil && !old.Truncated
			if !oldOK {
				oldContent = ""
			}
		}
	case "stage_hunks", "unstage":
		oldContent = previewPatch(ctx, application, name, args)
	}
	return oldContent, oldOK
}

func renderPreview(ctx context.Context, application *app.App, name string, args json.RawMessage, width int) string {
	body := strings.Join(previewLines(ctx, application, name, args, max(width-6, 20)), "\n")
	return "  " + theme.Styles.Fur.Render("│ ") + strings.ReplaceAll(body, "\n", "\n  "+theme.Styles.Fur.Render("│ "))
}

// previewPatch fetches the hunks a staging action would move.
func previewPatch(ctx context.Context, application *app.App, name string, args json.RawMessage) string {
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
	client := git.New(application.RepoRoot)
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
