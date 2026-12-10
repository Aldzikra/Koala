package render

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/aldzikra/koala/internal/cli/theme"
)

var (
	changeSummary = regexp.MustCompile(`^(\d+) files · \+(\d+) -(\d+)$`)
	pathLine      = regexp.MustCompile(`(^|\s)([^\s:]+:\d+)(\s|$)`)
)

// codeToolFormatter styles code_inspect findings and change summaries.
func codeToolFormatter(tool string, _ json.RawMessage) func(string) string {
	switch tool {
	case "code_inspect":
		return formatInspectLine
	case "edit_file", "apply_changes", "docs_generate":
		return formatChangeLine
	}
	return nil
}

func formatInspectLine(line string) string {
	trimmed := strings.TrimSpace(line)
	indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
	switch {
	case trimmed == "":
		return ""
	case strings.HasPrefix(trimmed, "Inspected "), trimmed == "Largest files:",
		strings.HasPrefix(trimmed, "Findings ("), trimmed == "No findings at the configured limits.":
		return indent + theme.Styles.ToolMetaBold.Render(trimmed)
	case strings.HasPrefix(trimmed, "→ "):
		return indent + theme.Styles.ToolSky.Render(trimmed)
	}
	for _, severity := range []struct {
		label string
		style lipgloss.Style
	}{
		{"high", theme.Styles.DiffDel},
		{"medium", theme.Styles.ToolWarn},
		{"low", theme.Styles.ToolDim},
	} {
		if strings.HasPrefix(trimmed, severity.label+" ") {
			rest := strings.TrimPrefix(trimmed, severity.label)
			return indent + severity.style.Render(severity.label) + styleFindingPath(rest)
		}
	}
	return indent + theme.Styles.ToolDim.Render(trimmed)
}

// styleFindingPath colours the path:line token blue.
func styleFindingPath(rest string) string {
	match := pathLine.FindStringSubmatchIndex(rest)
	if match == nil {
		return theme.Styles.ToolDim.Render(rest)
	}
	start, end := match[4], match[5]
	return theme.Styles.ToolDim.Render(rest[:start]) +
		theme.Styles.ToolSkyBold.Render(rest[start:end]) +
		theme.Styles.ToolDim.Render(rest[end:])
}

func formatChangeLine(line string) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return ""
	}
	if match := changeSummary.FindStringSubmatch(trimmed); match != nil {
		return theme.Styles.TextBold.Render(match[1]+" files") + " · " +
			theme.Styles.DiffAdd.Render("+"+match[2]) + " " +
			theme.Styles.DiffDel.Render("-"+match[3])
	}
	if strings.HasPrefix(trimmed, "rollback token:") {
		return theme.Styles.ToolDimItalic.Render(trimmed)
	}
	return theme.Styles.ToolDim.Render(trimmed)
}

// checkToolFormatter styles run_checks PASS/FAIL and its output tail.
func checkToolFormatter(tool string, _ json.RawMessage) func(string) string {
	if tool != "run_checks" {
		return nil
	}
	return formatRunCheckLine
}

func formatRunCheckLine(line string) string {
	trimmed := strings.TrimSpace(line)
	switch {
	case trimmed == "":
		return ""
	case strings.HasPrefix(trimmed, "PASS "):
		return theme.Styles.DiffAdd.Render(trimmed)
	case strings.HasPrefix(trimmed, "FAIL "):
		return theme.Styles.DiffDel.Render(trimmed)
	case strings.HasPrefix(trimmed, "CANCELLED "):
		return theme.Styles.ToolWarn.Render(trimmed)
	case strings.HasPrefix(trimmed, "rollback with"):
		return theme.Styles.Honey.Render(trimmed)
	case looksLikeCheckError(trimmed):
		return theme.Styles.ToolError.Render(line)
	default:
		return theme.Styles.ToolDim.Render(trimmed)
	}
}

func looksLikeCheckError(line string) bool {
	lower := strings.ToLower(line)
	for _, marker := range []string{"error", "fail", "panic", "cannot ", "undefined:", "expected ", "traceback", "exit status"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}
