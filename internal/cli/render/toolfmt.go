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

	var format func(string) string
	switch tool {
	case "git_status":
		format = formatStatusLine
	case "git_diff":
		format = formatDiffLine
	case "git_log":
		format = formatLogLine
	case "git_commit":
		format = formatCommitLine
	case "git_add":
		format = formatStagingLine
	case "git_branches":
		format = formatBranchLine
	case "git_push", "git_pull", "git_fetch", "git_switch":
		format = formatGitMessage
	case "git_stash":
		format = formatStashOutput(toolArgsSub(args))
	case "git_ops":
		format = formatGitOpsOutput(GitOpsAction(args), gitOpsSub(args))
	case "read_file":
		format = formatReadFileLine
	case "list_dir":
		format = formatListDirLine
	case "grep":
		format = func(line string) string { return formatGrepLine(line, args) }
	case "write_file":
		format = formatWriteLine
	case "readme_generate":
		if readmeMode(args) == "write" {
			format = formatWriteLine
		} else {
			format = formatJSONLine
		}
	}
	if format == nil {
		format = formatFallbackLine
	}

	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, format(line))
	}
	return out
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
