package render

import (
	"encoding/json"
	"strings"
)

// FormatToolOutput colours one tool's output line by line. It returns the
// lines already styled, without the tree prefix.
func FormatToolOutput(tool string, args json.RawMessage, text string) []string {
	clean := Sanitize(text)
	lines := strings.Split(clean, "\n")
	format := toolFormatter(tool, args)

	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, format(line))
	}
	return out
}

func toolFormatter(tool string, args json.RawMessage) func(string) string {
	if format := gitToolFormatter(tool, args); format != nil {
		return format
	}
	if format := fileToolFormatter(tool, args); format != nil {
		return format
	}
	if format := githubToolFormatter(tool, args); format != nil {
		return format
	}
	if format := codeToolFormatter(tool, args); format != nil {
		return format
	}
	if tool == "pr_review" {
		return formatReviewLine
	}
	if tool == "conflict_resolve" {
		return formatResolveLine
	}
	if tool == "undo" {
		return formatUndoLine
	}
	if tool == "security_check" {
		return formatSecurityLine
	}
	if format := checkToolFormatter(tool, args); format != nil {
		return format
	}
	return formatFallbackLine
}

func gitToolFormatter(tool string, args json.RawMessage) func(string) string {
	switch tool {
	case "git_status":
		return formatStatusLine
	case "git_diff":
		return formatDiffLine
	case "git_log":
		return formatLogLine
	case "git_commit":
		return formatCommitLine
	case "git_add":
		return formatStagingLine
	case "git_branches":
		return formatBranchLine
	case "git_push", "git_pull", "git_fetch", "git_switch":
		return formatGitMessage
	case "git_stash":
		return formatStashOutput(toolArgsSub(args))
	case "git_ops":
		return formatGitOpsOutput(GitOpsAction(args), gitOpsSub(args))
	}
	return nil
}

func fileToolFormatter(tool string, args json.RawMessage) func(string) string {
	switch tool {
	case "read_file":
		return formatReadFileLine
	case "list_dir":
		return formatListDirLine
	case "grep":
		return func(line string) string { return formatGrepLine(line, args) }
	case "write_file":
		return formatWriteLine
	case "readme_generate":
		return readmeFormatter(args)
	}
	return nil
}

func readmeFormatter(args json.RawMessage) func(string) string {
	if readmeMode(args) == "write" {
		return formatWriteLine
	}
	return formatJSONLine
}

func formatGitOpsOutput(action, sub string) func(string) string {
	switch strings.TrimSpace(action) {
	case "analyze_diff", "pr_summary":
		return formatAnalyzeLine
	case "hunks":
		return formatDiffLine
	case "stage_hunks", "unstage":
		return formatStagingLine
	case "split_commits", "semantic_commit":
		return formatCommitLine
	case "branch":
		if sub == "" || sub == "list" {
			return formatBranchLine
		}
		return formatGitMessage
	case "stash":
		return formatStashOutput(sub)
	case "conflicts":
		return formatConflictLine
	case "blame_context":
		return formatBlameLine
	case "backups":
		return formatBackupLine
	}
	return formatFallbackLine
}

func formatStashOutput(sub string) func(string) string {
	switch sub {
	case "show":
		return formatDiffLine
	case "", "list":
		return formatStashLine
	}
	return formatGitMessage
}
