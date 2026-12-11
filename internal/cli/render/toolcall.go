package render

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/cli/theme"
)

// ToolTitle turns git_commit into "Git Commit".
func ToolTitle(name string) string {
	words := strings.Split(Sanitize(name), "_")
	for i, word := range words {
		if word != "" {
			words[i] = strings.ToUpper(word[:1]) + word[1:]
		}
	}
	return strings.Join(words, " ")
}

// ToolCategory maps a tool to the label shown on its tree branch.
func ToolCategory(name string, args json.RawMessage) string {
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
	case "github_ops", "pr_review":
		return "gh"
	case "code_inspect", "edit_file", "apply_changes", "docs_generate":
		return "code"
	case "run_checks":
		return "check"
	case "security_check":
		return "sec"
	case "undo":
		return "undo"
	case "workflow_generate":
		if WorkflowMode(args) == "write" {
			return "write"
		}
		return "read"
	}
	if name == "git_ops" || strings.HasPrefix(name, "git_") {
		return "git"
	}
	return "tool"
}

// actionLabels name the tools whose label comes from their action argument.
var actionLabels = map[string]func(json.RawMessage) string{
	"security_check": securityLabel,
	"undo":           undoLabel,
	"pr_review":      reviewLabel,
}

// ToolLabel is the bold name shown after the category label.
func ToolLabel(name string, args json.RawMessage) string {
	if label, ok := actionLabels[name]; ok {
		return label(args)
	}
	switch name {
	case "read_file", "write_file":
		return pathLabel(args, ToolTitle(name))
	case "list_dir":
		return pathLabel(args, ".")
	case "grep":
		return patternLabel(args, ToolTitle(name))
	case "readme_generate":
		return readmeLabel(args)
	case "github_ops":
		return githubOpsLabel(args)
	case "workflow_generate":
		return workflowLabel(args)
	case "code_inspect":
		return pathLabel(args, "inspect")
	case "edit_file":
		return pathLabel(args, "edit")
	case "apply_changes":
		return changesLabel(args)
	case "docs_generate":
		return docsLabel(args)
	case "run_checks":
		return checksLabel(args)
	case "git_ops":
		return gitOpsLabel(args)
	}
	if strings.HasPrefix(name, "git_") {
		return Sanitize(strings.TrimPrefix(name, "git_"))
	}
	return ToolTitle(name)
}

func pathLabel(args json.RawMessage, fallback string) string {
	var in struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(args, &in)
	if path := strings.TrimSpace(in.Path); path != "" {
		return Sanitize(path)
	}
	return fallback
}

func patternLabel(args json.RawMessage, fallback string) string {
	var in struct {
		Pattern string `json:"pattern"`
	}
	_ = json.Unmarshal(args, &in)
	if pattern := strings.TrimSpace(in.Pattern); pattern != "" {
		return Sanitize(pattern)
	}
	return fallback
}

func readmeLabel(args json.RawMessage) string {
	var in struct {
		Mode       string `json:"mode"`
		OutputPath string `json:"output_path"`
	}
	_ = json.Unmarshal(args, &in)
	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		mode = "scan"
	}
	if mode != "write" {
		return "readme scan"
	}
	if path := strings.TrimSpace(in.OutputPath); path != "" {
		return Sanitize("readme write " + path)
	}
	return "readme write"
}

func gitOpsLabel(args json.RawMessage) string {
	var in struct {
		Action string `json:"action"`
		Sub    string `json:"sub"`
	}
	_ = json.Unmarshal(args, &in)
	label := "ops " + strings.TrimSpace(in.Action)
	if sub := strings.TrimSpace(in.Sub); sub != "" {
		label += " " + sub
	}
	return Sanitize(strings.TrimSpace(label))
}

// toolArgSkip names the arguments already shown in the label, so the compact
// summary does not repeat them.
func toolArgSkip(name string) map[string]bool {
	skip := map[string]bool{"content": true}
	switch name {
	case "read_file", "write_file", "list_dir":
		skip["path"] = true
	case "grep":
		skip["pattern"] = true
	case "readme_generate":
		skip["mode"] = true
		skip["output_path"] = true
	case "git_ops":
		skip["action"] = true
		skip["sub"] = true
	case "github_ops":
		skip["action"] = true
	case "workflow_generate":
		skip["mode"] = true
	case "code_inspect", "edit_file":
		skip["path"] = true
		skip["edits"] = true
	case "apply_changes":
		skip["changes"] = true
		skip["rollback"] = true
	case "docs_generate":
		skip["mode"] = true
		skip["path"] = true
		skip["changes"] = true
	case "run_checks":
		skip["which"] = true
	case "security_check":
		skip["action"] = true
	case "pr_review":
		skip["action"], skip["comments"], skip["summary"] = true, true, true
	case "undo":
		skip["action"], skip["id"], skip["last"] = true, true, true
	}
	return skip
}

// ToolArgsSummary is the compact fur suffix that keeps the call scannable.
func ToolArgsSummary(name string, args json.RawMessage) string {
	var all map[string]any
	if err := json.Unmarshal(args, &all); err != nil {
		return ""
	}
	skip := toolArgSkip(name)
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
		parts = append(parts, Sanitize(key+": "+value))
	}
	return ansi.Truncate(strings.Join(parts, "  "), 48, "…")
}

// ActivityColor is the accent of a tool's category.
func ActivityColor(category string) lipgloss.Color {
	switch category {
	case "read":
		return theme.Tool.Sky
	case "write":
		return theme.Tool.Write
	case "git":
		return theme.Tool.Git
	case "gh":
		return theme.Tool.GitHub
	case "code":
		return theme.Tool.Code
	case "check":
		return theme.Tool.Check
	case "sec":
		return theme.Tool.Sec
	case "undo":
		return theme.Tool.Undo
	}
	return theme.Tool.Meta
}

// ToolCall renders a tool invocation line.
func ToolCall(name string, args json.RawMessage, width int) string {
	category := ToolCategory(name, args)
	accent := lipgloss.NewStyle().Foreground(ActivityColor(category))
	label := theme.Styles.TextBold.Render(ToolLabel(name, args))
	if name == "git_ops" {
		label = renderGitOpsLabel(args)
	}
	if name == "github_ops" {
		label = renderGitHubLabel(args)
	}
	line := accent.Render("├─ ") + accent.Bold(true).Render("["+category+"]") + " " + label
	if summary := ToolArgsSummary(name, args); summary != "" {
		line += "  " + styleToolSummary(summary)
	}
	return ansi.Truncate(line, max(width-1, 20), "…")
}

// renderGitOpsLabel shows the concrete git_ops action, which is the useful
// part of the call, in the git accent.
func renderGitOpsLabel(args json.RawMessage) string {
	action := GitOpsAction(args)
	label := theme.Styles.TextBold.Render("ops")
	if action != "" {
		label += " " + theme.Styles.ToolGitBold.Render(Sanitize(action))
	}
	if sub := gitOpsSub(args); sub != "" {
		label += " " + theme.Styles.TextBold.Render(Sanitize(sub))
	}
	return label
}

// ToolResult renders the result block for a finished tool call.
func ToolResult(tool string, args json.RawMessage, text string, failed bool, width int) string {
	accent := lipgloss.NewStyle().Foreground(ActivityColor(ToolCategory(tool, args)))
	if tool == "" {
		accent = theme.Styles.ToolMeta
	}
	lines := FormatToolOutput(tool, args, text)
	for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[0])) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[len(lines)-1])) == "" {
		lines = lines[:len(lines)-1]
	}
	extra := 0
	// A draft review is read in full before it is submitted.
	whole := tool == "pr_review" && !failed && ReviewAction(args) == "draft"
	if len(lines) > 3 && !whole {
		extra = len(lines) - 3
		lines = lines[:3]
	}
	out := make([]string, 0, len(lines)+1)
	for _, line := range lines {
		cut := ansi.Truncate(line, max(width-6, 10), "…")
		if failed {
			out = append(out, accent.Render("│")+theme.Styles.ToolError.Render("  ✗ "+ansi.Strip(cut)))
			continue
		}
		out = append(out, accent.Render("│")+"    "+cut)
	}
	if extra > 0 {
		out = append(out, accent.Render("│")+theme.Styles.ToolMeta.Render(fmt.Sprintf("    … +%d lines (ctrl+o)", extra)))
	}
	if len(out) == 0 && failed {
		out = append(out, theme.Styles.ToolError.Render("│  ✗ failed"))
	}
	return strings.Join(out, "\n")
}

var (
	protectedBranches = []string{"main", "master"}
)

// SetProtectedBranches mirrors the git policy into the preview so a push to a
// protected branch is visibly called out before approval.
func SetProtectedBranches(branches []string) {
	if len(branches) == 0 {
		protectedBranches = nil
		return
	}
	protectedBranches = append([]string(nil), branches...)
}

// IsProtectedBranch reports whether name matches a configured protected branch.
func IsProtectedBranch(name string) bool {
	name = strings.TrimSpace(name)
	for _, branch := range protectedBranches {
		if strings.TrimSpace(branch) == name {
			return true
		}
	}
	return false
}

// ConfirmLines lists every tool argument so nothing is approved unseen.
func ConfirmLines(name string, raw json.RawMessage) []string {
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		return []string{Sanitize(string(raw))}
	}
	keys := make([]string, 0, len(args))
	for key := range args {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var lines []string
	for _, key := range keys {
		value := confirmValue(name, key, args[key])
		lines = append(lines, strings.Split(Sanitize(key+": "+value), "\n")...)
	}
	if name == "git_push" {
		if branch, ok := args["branch"].(string); ok && IsProtectedBranch(branch) {
			lines = append(lines, "! protected branch")
		}
	}
	return lines
}

// confirmValue compresses bulky arguments so the approval card stays readable.
func confirmValue(name, key string, value any) string {
	text := fmt.Sprint(value)
	if list, ok := value.([]any); ok {
		parts := make([]string, len(list))
		for i, item := range list {
			parts[i] = fmt.Sprint(item)
		}
		text = strings.Join(parts, ", ")
	}
	switch {
	case (name == "write_file" || name == "readme_generate") && key == "content":
		return fmt.Sprintf("%d lines", strings.Count(strings.TrimSuffix(text, "\n"), "\n")+1)
	case (name == "apply_changes" || name == "docs_generate") && key == "changes":
		if list, ok := value.([]any); ok {
			return fmt.Sprintf("%d operations", len(list))
		}
	case name == "edit_file" && key == "edits":
		if list, ok := value.([]any); ok {
			return fmt.Sprintf("%d replacements", len(list))
		}
	}
	return text
}
