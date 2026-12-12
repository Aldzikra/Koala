package render

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/aldzikra/koala/internal/cli/theme"
)

// --- commits --------------------------------------------------------------

var (
	commitNumberPattern = regexp.MustCompile(`^(\s*)(\d+)(\.\s+)([A-Za-z]+)(\([^)]*\))?(!?)(:\s+)(.*)$`)
	hashPattern         = regexp.MustCompile(`\b[0-9a-f]{7,40}\b`)
)

func formatCommitLine(line string) string {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "✓") || strings.Contains(strings.ToLower(line), "committed") {
		return theme.Styles.ToolOK.Render(line)
	}
	if strings.HasPrefix(trimmed, "- ") {
		leading := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		return leading + theme.Styles.ToolDim.Render("- ") + theme.Styles.ToolSky.Render(trimmed[2:])
	}
	if match := commitNumberPattern.FindStringSubmatch(line); match != nil {
		out := match[1] + theme.Styles.ToolMeta.Render(match[2]) + match[3] + theme.Styles.ToolLavBold.Render(match[4])
		if match[5] != "" {
			out += theme.Styles.ToolBark.Render(match[5])
		}
		out += match[6] + theme.Styles.ToolMeta.Render(match[7]) + theme.Styles.Text.Render(match[8])
		return out
	}
	return styleHashes(line)
}

func styleHashes(line string) string {
	base := theme.Styles.ToolDim
	if strings.HasPrefix(strings.TrimSpace(line), "- ") {
		base = theme.Styles.ToolDim
	}
	return styleMatches(line, hashPattern, func(_ string) lipgloss.Style { return theme.Styles.ToolBark }, base)
}

// --- staging --------------------------------------------------------------

var (
	stagedPattern  = regexp.MustCompile(`^(\s*)((?i:staged|unstaged)):(\s*)(.*)$`)
	stagedHunkLine = regexp.MustCompile(`^(\s*)((?i:staged|unstaged) hunk\(s\))(\s+)(.*)$`)
)

func formatStagingLine(line string) string {
	if analyzeLinePattern.MatchString(line) {
		return formatAnalyzeLine(line)
	}
	if match := stagedPattern.FindStringSubmatch(line); match != nil {
		paths := stylePathList(match[4], strings.EqualFold(match[2], "staged"))
		return match[1] + theme.Styles.ToolMetaBold.Render(match[2]+":") + match[3] + paths
	}
	if match := stagedHunkLine.FindStringSubmatch(line); match != nil {
		rest := formatFallbackLine(match[4])
		return match[1] + theme.Styles.DiffAdd.Render(match[2]) + match[3] + rest
	}
	if isStatusLine(line) {
		return formatStatusLine(line)
	}
	return formatFallbackLine(line)
}

// isStatusLine recognises the XY<space>path rows stagedStatus reports after an
// add, so the new status letter (A for a new file) is styled.
func isStatusLine(line string) bool {
	if len(line) < 3 || line[2] != ' ' {
		return false
	}
	letter, _, _ := FileStatus(line[0], line[1])
	return letter != ""
}

func stylePathList(list string, staged bool) string {
	if list == "" {
		return ""
	}
	parts := strings.Split(list, ", ")
	style := theme.Styles.DiffMod
	if staged {
		style = theme.Styles.DiffAdd
	}
	for i, part := range parts {
		parts[i] = style.Render(part)
	}
	return strings.Join(parts, theme.Styles.ToolMeta.Render(", "))
}

// --- branches -------------------------------------------------------------

var (
	opsBranchPattern   = regexp.MustCompile(`^(\*| ) (\S+)(  )(.*?)(  ahead )(\d+)(  behind )(\d+)(\s*)$`)
	plainBranchPattern = regexp.MustCompile(`^(\*| ) (\S+)( )(.*)$`)
)

func formatBranchLine(line string) string {
	if strings.TrimSpace(line) == "" {
		return ""
	}
	if match := opsBranchPattern.FindStringSubmatch(line); match != nil {
		return branchMark(match[1]) + " " + branchName(match[1], match[2]) + match[3] +
			theme.Styles.ToolMeta.Render(match[4]) + theme.Styles.ToolMeta.Render(match[5]) + theme.Styles.ToolOK.Render(match[6]) +
			theme.Styles.ToolMeta.Render(match[7]) + theme.Styles.ToolWarn.Render(match[8]) + match[9]
	}
	if match := plainBranchPattern.FindStringSubmatch(line); match != nil {
		return branchMark(match[1]) + " " + branchName(match[1], match[2]) + match[3] + theme.Styles.ToolMeta.Render(match[4])
	}
	return formatFallbackLine(line)
}

func branchMark(mark string) string {
	if mark == "*" {
		return theme.Styles.EarBold.Render("*")
	}
	return mark
}

func branchName(mark, name string) string {
	if mark == "*" {
		return theme.Styles.EarBold.Render(name)
	}
	return theme.Styles.Text.Render(name)
}

// --- log and blame --------------------------------------------------------

var logLinePattern = regexp.MustCompile(`^([0-9a-f]{7,40}) \(([^)]*)\) (.+?): (.*)$`)

func formatLogLine(line string) string {
	if match := logLinePattern.FindStringSubmatch(line); match != nil {
		return theme.Styles.ToolBark.Render(match[1]) + theme.Styles.ToolMeta.Render(" (") + theme.Styles.ToolDim.Render(match[2]) +
			theme.Styles.ToolMeta.Render(") ") + theme.Styles.ToolMeta.Render(match[3]) + theme.Styles.ToolMeta.Render(": ") + theme.Styles.Text.Render(match[4])
	}
	return formatFallbackLine(line)
}

func formatBlameLine(line string) string {
	parts := strings.SplitN(line, " | ", 6)
	if len(parts) != 6 {
		return formatFallbackLine(line)
	}
	return theme.Styles.ToolDim.Render(parts[0]) + theme.Styles.ToolMeta.Render(" | ") + theme.Styles.ToolBark.Render(parts[1]) +
		theme.Styles.ToolMeta.Render(" | ") + theme.Styles.ToolMeta.Render(parts[2]) + theme.Styles.ToolMeta.Render(" | ") +
		theme.Styles.ToolDim.Render(parts[3]) + theme.Styles.ToolMeta.Render(" | ") + theme.Styles.Text.Render(parts[4]) +
		theme.Styles.ToolMeta.Render(" | ") + theme.Styles.Text.Render(parts[5])
}

// --- conflicts ------------------------------------------------------------

var conflictFilePattern = regexp.MustCompile(`^(.+?)(\s+\((?:.*)\))$`)

func formatConflictLine(line string) string {
	trimmed := strings.TrimSpace(line)
	switch trimmed {
	case "=== OURS ===":
		return theme.Styles.Ear.Render("=== ") + theme.Styles.ToolSkyBold.Render("OURS") + theme.Styles.Ear.Render(" ===")
	case "=== THEIRS ===":
		return theme.Styles.Ear.Render("=== ") + theme.Styles.ToolLavBold.Render("THEIRS") + theme.Styles.Ear.Render(" ===")
	case "=== BASE ===":
		return theme.Styles.Ear.Render("=== ") + theme.Styles.ToolMetaBold.Render("BASE") + theme.Styles.Ear.Render(" ===")
	}
	if match := conflictFilePattern.FindStringSubmatch(line); match != nil {
		return theme.Styles.DiffDel.Render(match[1]) + theme.Styles.ToolMeta.Render(match[2])
	}
	return theme.Styles.ToolDim.Render(line)
}

// --- backups and stashes --------------------------------------------------

var backupLinePattern = regexp.MustCompile(`^(\S+)(\s+)(\S+)(\s+)(.*)$`)
var stashLinePattern = regexp.MustCompile(`^(stash@\{\d+\})(\s+)(.*)$`)

func formatBackupLine(line string) string {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "restore ") {
		if label, command, ok := strings.Cut(trimmed, ":"); ok {
			leading := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			return leading + theme.Styles.ToolMeta.Render(label+":") + theme.Styles.ToolSky.Render(command)
		}
	}
	if match := backupLinePattern.FindStringSubmatch(line); match != nil {
		return theme.Styles.ToolBark.Render(match[1]) + match[2] + theme.Styles.ToolDim.Render(match[3]) +
			match[4] + theme.Styles.ToolDim.Render(match[5])
	}
	return fmtBackupFallback(line)
}

func fmtBackupFallback(line string) string {
	if strings.TrimSpace(line) == "no backups" || strings.TrimSpace(line) == "no stashes" {
		return theme.Styles.ToolDim.Render(line)
	}
	return formatFallbackLine(line)
}

func formatStashLine(line string) string {
	if match := stashLinePattern.FindStringSubmatch(line); match != nil {
		return theme.Styles.ToolBark.Render(match[1]) + match[2] + theme.Styles.Text.Render(match[3])
	}
	return formatFallbackLine(line)
}

// --- git messages ---------------------------------------------------------

func formatGitMessage(line string) string {
	trimmed := strings.TrimSpace(line)
	lower := strings.ToLower(trimmed)
	if isGitFailure(lower) {
		return theme.Styles.DiffMod.Render(line)
	}
	if colored, ok := formatProtectedBranch(line, lower); ok {
		return colored
	}
	if colored, ok := formatGitPrefix(line, trimmed); ok {
		return colored
	}
	if strings.Contains(lower, "error") || strings.Contains(lower, "failed") {
		return theme.Styles.ToolError.Render(line)
	}
	return formatFallbackLine(line)
}

func isGitFailure(lower string) bool {
	return strings.HasPrefix(lower, "!") || strings.Contains(lower, "non-fast-forward") ||
		(strings.Contains(lower, "conflict") && !strings.Contains(lower, "no conflict"))
}

func formatProtectedBranch(line, lower string) (string, bool) {
	if !strings.Contains(lower, "protected branch") {
		return "", false
	}
	index := strings.Index(line, "(protected branch)")
	if index < 0 {
		return "", false
	}
	return theme.Styles.ToolOK.Render(line[:index]) + theme.Styles.DiffMod.Render(line[index:]), true
}

func formatGitPrefix(line, trimmed string) (string, bool) {
	prefixes := []string{
		"Successfully pushed to remote", "Successfully pulled from remote",
		"Fetched from remote", "Switched to ", "switched to ",
		"created and switched to ", "renamed ", "deleted merged branch ",
		"force-deleted branch ", "stashed changes: ", "applied ", "popped ",
		"dropped ", "Stash ", "switched to ",
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(trimmed, prefix) {
			return formatPrefixedGitLine(line, trimmed, prefix), true
		}
	}
	return "", false
}

func formatPrefixedGitLine(line, trimmed, prefix string) string {
	rest := strings.TrimPrefix(trimmed, prefix)
	if rest == "" {
		return theme.Styles.ToolOK.Render(line)
	}
	switch {
	case strings.HasPrefix(prefix, "renamed "):
		if old, next, ok := strings.Cut(rest, " to "); ok {
			return theme.Styles.ToolOK.Render(strings.TrimSuffix(line, rest)) + theme.Styles.Ear.Render(old) +
				theme.Styles.ToolMeta.Render(" to ") + theme.Styles.Ear.Render(next)
		}
	case strings.HasPrefix(prefix, "stashed changes: "):
		return theme.Styles.ToolOK.Render(strings.TrimSuffix(line, rest)) + theme.Styles.Text.Render(rest)
	case isGitBranchPrefix(prefix):
		name, tail, _ := strings.Cut(rest, " ")
		return theme.Styles.ToolOK.Render(strings.TrimSuffix(line, rest)) + theme.Styles.Ear.Render(name) + theme.Styles.Text.Render(tail)
	}
	return theme.Styles.ToolOK.Render(line)
}

func isGitBranchPrefix(prefix string) bool {
	return strings.Contains(prefix, "branch ") || strings.HasPrefix(prefix, "Switched to") ||
		strings.HasPrefix(prefix, "switched to") || strings.HasPrefix(prefix, "created and switched to")
}
