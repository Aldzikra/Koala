// toolfmt_github.go colours pull requests, checks, workflow runs, and generated
// workflow diffs.
package render

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/aldzikra/koala/internal/cli/theme"
)

var (
	prHeadingPattern   = regexp.MustCompile(`^#(\d+)\s+(.*)$`)
	prStatePattern     = regexp.MustCompile(`^state (\S+) · draft (\S+) · review (\S+) · mergeable (\S+)$`)
	prBranchPattern    = regexp.MustCompile(`^branch (\S+) → (\S+)$`)
	prListPattern      = regexp.MustCompile(`^#(\d+) (\S+) (\S+) (\S+) (\S+) → (\S+)  (.*)$`)
	checkLinePattern   = regexp.MustCompile(`^  (ok|fail|…) (.+?) (\S+)$`)
	runLinePattern     = regexp.MustCompile(`^(\d+) (.+?) (\S+)/(\S+) (\S+) (\S+)$`)
	runHeaderPattern   = regexp.MustCompile(`^run (\d+) (.+?) (\S+)/(\S+) branch (\S+)$`)
	runBodyPattern     = regexp.MustCompile(`^(\s+)(ok|fail|…) (job )?(.+?) (\S+)$`)
	commentPattern     = regexp.MustCompile(`^(review|discussion)(?: (\S+):(\d+))? @(\S+): (.*)$`)
	pathLineRefPattern = regexp.MustCompile(`\b[\w./-]+\.\w+:\d+\b`)
)

// GitHubAction returns the concrete github_ops action.
func GitHubAction(args json.RawMessage) string {
	var in struct {
		Action string `json:"action"`
	}
	_ = json.Unmarshal(args, &in)
	return strings.TrimSpace(in.Action)
}

// WorkflowMode returns scan or write for workflow_generate.
func WorkflowMode(args json.RawMessage) string {
	var in struct {
		Mode string `json:"mode"`
	}
	_ = json.Unmarshal(args, &in)
	if mode := strings.TrimSpace(in.Mode); mode != "" {
		return mode
	}
	return "scan"
}

func githubOpsLabel(args json.RawMessage) string {
	action := GitHubAction(args)
	if action == "" {
		return "ops"
	}
	return Sanitize("ops " + action)
}

func workflowLabel(args json.RawMessage) string {
	return Sanitize("workflows " + WorkflowMode(args))
}

func renderGitHubLabel(args json.RawMessage) string {
	action := GitHubAction(args)
	label := theme.Styles.TextBold.Render("ops")
	if action != "" {
		label += " " + theme.Styles.ToolGitHubBold.Render(Sanitize(action))
	}
	return label
}

func githubToolFormatter(tool string, args json.RawMessage) func(string) string {
	switch tool {
	case "github_ops":
		action := GitHubAction(args)
		return func(line string) string { return formatGitHubLine(action, line) }
	case "workflow_generate":
		return formatWorkflowLine
	}
	return nil
}

func formatGitHubLine(action, line string) string {
	switch action {
	case "pr_status", "pr_create":
		return formatPRStatusLine(line)
	case "pr_list":
		return formatPRListLine(line)
	case "pr_comments":
		return formatCommentLine(line)
	case "runs_list":
		return formatRunListLine(line)
	case "run_view", "run_wait", "run_rerun":
		return formatRunBodyLine(line)
	}
	return formatFallbackLine(line)
}

func formatPRStatusLine(line string) string {
	trimmed := strings.TrimSpace(line)
	switch {
	case trimmed == "checks:":
		return theme.Styles.ToolMetaBold.Render(line)
	case strings.HasPrefix(trimmed, "author "):
		return theme.Styles.ToolMeta.Render("author ") + theme.Styles.ToolBark.Render(strings.TrimPrefix(trimmed, "author "))
	case strings.HasPrefix(trimmed, "url "):
		return theme.Styles.ToolMeta.Render("url ") + theme.Styles.ToolSky.Render(strings.TrimPrefix(trimmed, "url "))
	}
	if match := prHeadingPattern.FindStringSubmatch(trimmed); match != nil {
		return theme.Styles.ToolGitHubBold.Render("#"+match[1]) + " " + theme.Styles.TextBold.Render(match[2])
	}
	if match := prStatePattern.FindStringSubmatch(trimmed); match != nil {
		return formatPRState(match)
	}
	if match := prBranchPattern.FindStringSubmatch(trimmed); match != nil {
		return theme.Styles.ToolMeta.Render("branch ") + theme.Styles.ToolSky.Render(match[1]) +
			theme.Styles.ToolMeta.Render(" → ") + theme.Styles.Ear.Render(match[2])
	}
	if match := checkLinePattern.FindStringSubmatch(line); match != nil {
		return formatCheckLine(match[1], match[2], match[3])
	}
	return formatFallbackLine(line)
}

func formatPRState(match []string) string {
	stateStyle := theme.Styles.ToolMeta
	if strings.EqualFold(match[2], "yes") {
		stateStyle = theme.Styles.ToolDim
	} else {
		switch strings.ToLower(match[1]) {
		case "open":
			stateStyle = theme.Styles.ToolOK
		case "merged":
			stateStyle = theme.Styles.ToolLavBold
		case "closed":
			stateStyle = theme.Styles.ToolError
		}
	}
	reviewStyle := theme.Styles.ToolDim
	if strings.EqualFold(strings.ReplaceAll(match[3], "_", " "), "approved") {
		reviewStyle = theme.Styles.ToolOK
	}
	return theme.Styles.ToolMeta.Render("state ") + stateStyle.Render(match[1]) +
		theme.Styles.ToolMeta.Render(" · draft ") + theme.Styles.ToolDim.Render(match[2]) +
		theme.Styles.ToolMeta.Render(" · review ") + reviewStyle.Render(match[3]) +
		theme.Styles.ToolMeta.Render(" · mergeable ") + theme.Styles.ToolDim.Render(match[4])
}

func formatCheckLine(mark, name, state string) string {
	style := theme.Styles.ToolWarn
	upper := strings.ToUpper(state)
	switch {
	case strings.EqualFold(mark, "ok") && upper == "SKIPPED":
		style = theme.Styles.ToolDim
	case strings.EqualFold(mark, "ok"):
		style = theme.Styles.ToolOK
	case strings.EqualFold(mark, "fail"):
		style = theme.Styles.ToolError
	}
	return "  " + style.Render(mark) + " " + theme.Styles.Text.Render(name) +
		" " + theme.Styles.ToolDim.Render(state)
}

func formatPRListLine(line string) string {
	match := prListPattern.FindStringSubmatch(strings.TrimSpace(line))
	if match == nil {
		return formatFallbackLine(line)
	}
	stateStyle := theme.Styles.ToolMeta
	switch strings.ToLower(match[2]) {
	case "open":
		stateStyle = theme.Styles.ToolOK
	case "merged":
		stateStyle = theme.Styles.ToolLavBold
	case "closed":
		stateStyle = theme.Styles.ToolError
	}
	reviewStyle := theme.Styles.ToolMeta
	if strings.EqualFold(strings.ReplaceAll(match[4], "_", " "), "approved") {
		reviewStyle = theme.Styles.ToolOK
	}
	return theme.Styles.ToolGitHubBold.Render("#"+match[1]) + " " + stateStyle.Render(match[2]) + " " +
		theme.Styles.ToolDim.Render(match[3]) + " " +
		reviewStyle.Render(match[4]) + " " +
		theme.Styles.ToolSky.Render(match[5]) + theme.Styles.ToolMeta.Render(" → ") +
		theme.Styles.Ear.Render(match[6]) + "  " + theme.Styles.Text.Render(match[7])
}

func formatCommentLine(line string) string {
	match := commentPattern.FindStringSubmatch(strings.TrimSpace(line))
	if match == nil {
		return formatFallbackLine(line)
	}
	out := theme.Styles.ToolLavBold.Render(match[1])
	if match[2] != "" {
		out += " " + theme.Styles.ToolSky.Render(match[2]+":"+match[3])
	}
	out += " " + theme.Styles.ToolBark.Render("@"+match[4]) + theme.Styles.ToolMeta.Render(": ") +
		theme.Styles.Text.Render(match[5])
	return out
}

func formatRunListLine(line string) string {
	match := runLinePattern.FindStringSubmatch(strings.TrimSpace(line))
	if match == nil {
		return formatFallbackLine(line)
	}
	return theme.Styles.ToolBark.Render(match[1]) + " " + theme.Styles.Text.Render(match[2]) + " " +
		runConclusionStyle(match[3]).Render(match[3]) + theme.Styles.ToolMeta.Render("/") +
		runConclusionStyle(match[4]).Render(match[4]) + " " +
		theme.Styles.ToolSky.Render(match[5]) + " " + theme.Styles.ToolDim.Render(match[6])
}

func formatRunBodyLine(line string) string {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "failed log ") {
		return theme.Styles.ToolError.Bold(true).Render(line)
	}
	if match := runHeaderPattern.FindStringSubmatch(trimmed); match != nil {
		return theme.Styles.ToolMeta.Render("run ") + theme.Styles.ToolBark.Render(match[1]) + " " +
			theme.Styles.Text.Render(match[2]) + " " + runConclusionStyle(match[3]).Render(match[3]) +
			theme.Styles.ToolMeta.Render("/") + runConclusionStyle(match[4]).Render(match[4]) +
			theme.Styles.ToolMeta.Render(" branch ") + theme.Styles.ToolSky.Render(match[5])
	}
	if match := runBodyPattern.FindStringSubmatch(line); match != nil {
		style := theme.Styles.ToolWarn
		switch {
		case strings.EqualFold(match[2], "ok"):
			style = theme.Styles.ToolOK
		case strings.EqualFold(match[2], "fail"):
			style = theme.Styles.ToolError
		}
		return match[1] + style.Render(match[2]) + " " + match[3] + theme.Styles.Text.Render(match[4]) +
			" " + theme.Styles.ToolDim.Render(match[5])
	}
	if isRunErrorLine(trimmed) {
		return theme.Styles.ToolError.Render(line)
	}
	return stylePathRefs(line)
}

func runConclusionStyle(conclusion string) lipgloss.Style {
	switch strings.ToUpper(conclusion) {
	case "SUCCESS":
		return theme.Styles.ToolOK
	case "FAILURE", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE":
		return theme.Styles.ToolError
	case "SKIPPED":
		return theme.Styles.ToolDim
	default:
		return theme.Styles.ToolWarn
	}
}

func isRunErrorLine(line string) bool {
	lower := strings.ToLower(line)
	for _, marker := range []string{"error", "panic", "fatal", "failed", "fail:"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func stylePathRefs(line string) string {
	return styleMatches(line, pathLineRefPattern, func(string) lipgloss.Style {
		return theme.Styles.ToolSky
	}, theme.Styles.ToolDim)
}

func formatWorkflowLine(line string) string {
	trimmed := strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(trimmed, "wrote "):
		return theme.Styles.ToolOK.Render(line)
	case trimmed == "diff:":
		return theme.Styles.ToolMetaBold.Render(line)
	case strings.HasPrefix(line, "---"), strings.HasPrefix(line, "+++"):
		return theme.Styles.TextBold.Render(line)
	case strings.HasPrefix(line, "+"):
		return theme.Styles.DiffAddLine.Render(line)
	case strings.HasPrefix(line, "-"):
		return theme.Styles.DiffDelLine.Render(line)
	case strings.HasPrefix(trimmed, "jobs: "):
		indent := strings.TrimSuffix(line, trimmed)
		return indent + theme.Styles.ToolMeta.Render("jobs: ") +
			theme.Styles.ToolSky.Render(strings.TrimPrefix(trimmed, "jobs: "))
	case strings.HasPrefix(trimmed, ".github/"):
		return theme.Styles.ToolSky.Render(line)
	}
	return formatFallbackLine(line)
}
