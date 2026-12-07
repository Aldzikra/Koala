package cli

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// formatToolOutput colours one tool's output line by line. It returns the
// lines already styled, without the tree prefix.
func formatToolOutput(tool string, args json.RawMessage, text string) []string {
	clean := sanitize(text)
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
		format = formatGitOpsOutput(gitOpsAction(args), gitOpsSub(args))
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

// --- diff -----------------------------------------------------------------

var diffMetadata = []string{
	"diff --git", "index ", "--- ", "+++ ", "new file mode", "deleted file mode",
	"similarity index", "rename from", "rename to", "old mode", "new mode",
}

func formatDiffLine(line string) string {
	if line == "" {
		return ""
	}
	if strings.HasPrefix(line, "#") {
		index := 1
		for index < len(line) && line[index] >= '0' && line[index] <= '9' {
			index++
		}
		if index > 1 {
			prefix, rest := line[:index], line[index:]
			space := ""
			if strings.HasPrefix(rest, " ") {
				space, rest = " ", rest[1:]
			}
			return lavenderB.Render(prefix) + space + formatDiffLine(rest)
		}
	}
	for _, prefix := range diffMetadata {
		if strings.HasPrefix(line, prefix) {
			return furS.Bold(true).Render(line)
		}
	}
	switch {
	case strings.HasPrefix(line, "@@"):
		if end := strings.Index(line[2:], "@@"); end >= 0 {
			end += 4
			return barkS.Render(line[:end]) + furS.Render(line[end:])
		}
		return barkS.Render(line)
	case strings.HasPrefix(line, `\ No newline`):
		return shadeI.Render(line)
	case strings.HasPrefix(line, "+"):
		return sproutS.Render(line)
	case strings.HasPrefix(line, "-"):
		return emberS.Render(line)
	case strings.HasPrefix(line, " "):
		return shadeS.Render(line)
	}
	return shadeS.Render(line)
}

// --- status ---------------------------------------------------------------

func formatStatusLine(line string) string {
	if strings.TrimSpace(line) == "working tree clean" {
		return sproutS.Render(line)
	}
	if len(line) < 3 || line[2] != ' ' {
		return formatFallbackLine(line)
	}
	code, path := line[:2], line[3:]
	return styleStatusCode(code) + " " + styleStatusPath(path)
}

func styleStatusCode(code string) string {
	if len(code) < 2 {
		return furS.Render(code)
	}
	x, y := code[0], code[1]
	if x == '?' && y == '?' {
		return furS.Render(code)
	}
	if isConflictCode(x, y) {
		return emberB.Render(code)
	}
	var out strings.Builder
	out.WriteString(styleStatusIndex(x))
	out.WriteString(styleStatusWork(y))
	return out.String()
}

func isConflictCode(x, y byte) bool {
	switch string([]byte{x, y}) {
	case "UU", "AA", "DD", "AU", "UA", "DU", "UD":
		return true
	}
	return false
}

func styleStatusIndex(c byte) string {
	switch c {
	case ' ', '.':
		return string(c)
	case '?':
		return furS.Render("?")
	}
	return sproutS.Render(string(c))
}

func styleStatusWork(c byte) string {
	switch c {
	case ' ', '.':
		return string(c)
	case '?':
		return furS.Render("?")
	case 'M':
		return honeyS.Render("M")
	case 'D':
		return emberS.Render("D")
	}
	return honeyS.Render(string(c))
}

func styleStatusPath(path string) string {
	if old, next, ok := strings.Cut(path, " -> "); ok {
		return shadeS.Render(old) + furS.Render(" -> ") + textS.Render(next)
	}
	return textS.Render(path)
}

func styleSingleStatus(code string) string {
	switch code {
	case "A":
		return sproutB.Render(code)
	case "M", "R", "C":
		return honeyB.Render(code)
	case "D", "U":
		return emberB.Render(code)
	case "?":
		return furS.Render(code)
	}
	return textS.Render(code)
}

// --- analyze_diff and pr_summary -----------------------------------------

var (
	analyzeLinePattern = regexp.MustCompile(`^(\S+)(\s+)(\+\d+ -\d+)(\s+)(.+?)(\s+)\[([^\]]+)\](?:(\s+)\[([^\]]+)\])?$`)
	analyzeSummary     = regexp.MustCompile(`^(\d+)(\s+file\(s\)\s+·\s+)(\+\d+)(\s+)(-\d+)(\s+·\s+dominant category:\s+)(.*)$`)
	countPattern       = regexp.MustCompile(`\+\d+ -\d+`)
	countPairPattern   = regexp.MustCompile(`^(\+\d+)(\s+)(-\d+)$`)
)

func formatAnalyzeLine(line string) string {
	if strings.HasPrefix(strings.TrimSpace(line), "|") {
		return formatPipeRow(line)
	}
	if match := analyzeSummary.FindStringSubmatch(line); match != nil {
		return furS.Render(match[1]) + furS.Render(match[2]) +
			sproutS.Render(match[3]) + match[4] + emberS.Render(match[5]) +
			furS.Render(match[6]) + furS.Render(match[7])
	}
	if match := analyzeLinePattern.FindStringSubmatch(line); match != nil {
		out := styleSingleStatus(match[1]) + match[2] + styleCounts(match[3]) + match[4] +
			textS.Render(match[5]) + match[6] + "[" + styleCategory(match[7]) + "]"
		if match[9] != "" {
			out += match[8] + "[" + styleFlags(match[9]) + "]"
		}
		return out
	}
	if strings.HasPrefix(line, "## ") {
		return earB.Render(line)
	}
	if count := countPattern.FindStringIndex(line); count != nil && !strings.Contains(line, "file(s)") {
		return shadeS.Render(line[:count[0]]) + styleCounts(line[count[0]:count[1]]) + shadeS.Render(line[count[1]:])
	}
	return formatFallbackLine(line)
}

func styleCounts(text string) string {
	match := countPairPattern.FindStringSubmatch(text)
	if match == nil {
		return sproutS.Render(text)
	}
	return sproutS.Render(match[1]) + match[2] + emberS.Render(match[3])
}

func styleCategory(name string) string {
	name = strings.TrimSpace(strings.Trim(name, "[]"))
	switch name {
	case "code":
		return skyS.Render(name)
	case "test":
		return lavenderS.Render(name)
	case "docs":
		return barkS.Render(name)
	case "config", "deps":
		return honeyS.Render(name)
	case "migration":
		return emberS.Render(name)
	}
	return textS.Render(name)
}

func styleFlags(flags string) string {
	parts := strings.Split(flags, ", ")
	for i, flag := range parts {
		switch {
		case strings.HasPrefix(flag, "RISK:"):
			parts[i] = honeyB.Render(flag)
		case flag == "SECRET?":
			parts[i] = emberB.Render(flag)
		default:
			parts[i] = shadeS.Render(flag)
		}
	}
	return strings.Join(parts, furS.Render(", "))
}

func formatPipeRow(line string) string {
	cells := strings.Split(line, "|")
	for i := 1; i < len(cells)-1; i++ {
		cell := cells[i]
		trimmed := strings.TrimSpace(cell)
		if trimmed == "" {
			continue
		}
		leading := cell[:len(cell)-len(strings.TrimLeft(cell, " \t"))]
		trailing := cell[len(strings.TrimRight(cell, " \t")):]
		var styled string
		switch {
		case isSeparatorCell(trimmed):
			styled = rimS.Render(trimmed)
		case countPattern.MatchString(trimmed):
			styled = styleCounts(trimmed)
		case isCategoryWord(trimmed):
			styled = styleCategory(trimmed)
		case i == 1:
			styled = textS.Render(trimmed)
		default:
			styled = furS.Bold(true).Render(trimmed)
		}
		cells[i] = leading + styled + trailing
	}
	return strings.Join(cells, "|")
}

func isCategoryWord(text string) bool {
	switch text {
	case "code", "test", "docs", "config", "deps", "migration":
		return true
	}
	return false
}

// --- commits --------------------------------------------------------------

var (
	commitNumberPattern = regexp.MustCompile(`^(\s*)(\d+)(\.\s+)([A-Za-z]+)(\([^)]*\))?(!?)(:\s+)(.*)$`)
	hashPattern         = regexp.MustCompile(`\b[0-9a-f]{7,40}\b`)
)

func formatCommitLine(line string) string {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "✓") || strings.Contains(strings.ToLower(line), "committed") {
		return sproutS.Render(line)
	}
	if strings.HasPrefix(trimmed, "- ") {
		leading := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		return leading + shadeS.Render("- ") + skyS.Render(trimmed[2:])
	}
	if match := commitNumberPattern.FindStringSubmatch(line); match != nil {
		out := match[1] + furS.Render(match[2]) + match[3] + lavenderB.Render(match[4])
		if match[5] != "" {
			out += barkS.Render(match[5])
		}
		out += match[6] + furS.Render(match[7]) + textS.Render(match[8])
		return out
	}
	return styleHashes(line)
}

func styleHashes(line string) string {
	base := shadeS
	if strings.HasPrefix(strings.TrimSpace(line), "- ") {
		base = shadeS
	}
	return styleMatches(line, hashPattern, func(_ string) lipgloss.Style { return barkS }, base)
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
		return match[1] + furS.Bold(true).Render(match[2]+":") + match[3] + paths
	}
	if match := stagedHunkLine.FindStringSubmatch(line); match != nil {
		rest := formatFallbackLine(match[4])
		return match[1] + sproutB.Render(match[2]) + match[3] + rest
	}
	return formatFallbackLine(line)
}

func stylePathList(list string, staged bool) string {
	if list == "" {
		return ""
	}
	parts := strings.Split(list, ", ")
	style := honeyS
	if staged {
		style = sproutS
	}
	for i, part := range parts {
		parts[i] = style.Render(part)
	}
	return strings.Join(parts, furS.Render(", "))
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
			furS.Render(match[4]) + furS.Render(match[5]) + sproutS.Render(match[6]) +
			furS.Render(match[7]) + honeyS.Render(match[8]) + match[9]
	}
	if match := plainBranchPattern.FindStringSubmatch(line); match != nil {
		return branchMark(match[1]) + " " + branchName(match[1], match[2]) + match[3] + furS.Render(match[4])
	}
	return formatFallbackLine(line)
}

func branchMark(mark string) string {
	if mark == "*" {
		return earB.Render("*")
	}
	return mark
}

func branchName(mark, name string) string {
	if mark == "*" {
		return earB.Render(name)
	}
	return textS.Render(name)
}

// --- log and blame --------------------------------------------------------

var logLinePattern = regexp.MustCompile(`^([0-9a-f]{7,40}) \(([^)]*)\) (.+?): (.*)$`)

func formatLogLine(line string) string {
	if match := logLinePattern.FindStringSubmatch(line); match != nil {
		return barkS.Render(match[1]) + furS.Render(" (") + shadeS.Render(match[2]) +
			furS.Render(") ") + furS.Render(match[3]) + furS.Render(": ") + textS.Render(match[4])
	}
	return formatFallbackLine(line)
}

func formatBlameLine(line string) string {
	parts := strings.SplitN(line, " | ", 6)
	if len(parts) != 6 {
		return formatFallbackLine(line)
	}
	return shadeS.Render(parts[0]) + furS.Render(" | ") + barkS.Render(parts[1]) +
		furS.Render(" | ") + furS.Render(parts[2]) + furS.Render(" | ") +
		shadeS.Render(parts[3]) + furS.Render(" | ") + textS.Render(parts[4]) +
		furS.Render(" | ") + textS.Render(parts[5])
}

// --- conflicts ------------------------------------------------------------

var conflictFilePattern = regexp.MustCompile(`^(.+?)(\s+\((?:.*)\))$`)

func formatConflictLine(line string) string {
	trimmed := strings.TrimSpace(line)
	switch trimmed {
	case "=== OURS ===":
		return earS.Render("=== ") + skyB.Render("OURS") + earS.Render(" ===")
	case "=== THEIRS ===":
		return earS.Render("=== ") + lavenderB.Render("THEIRS") + earS.Render(" ===")
	case "=== BASE ===":
		return earS.Render("=== ") + furS.Bold(true).Render("BASE") + earS.Render(" ===")
	}
	if match := conflictFilePattern.FindStringSubmatch(line); match != nil {
		return emberB.Render(match[1]) + furS.Render(match[2])
	}
	return shadeS.Render(line)
}

// --- backups and stashes --------------------------------------------------

var backupLinePattern = regexp.MustCompile(`^(\S+)(\s+)(\S+)(\s+)(.*)$`)
var stashLinePattern = regexp.MustCompile(`^(stash@\{\d+\})(\s+)(.*)$`)

func formatBackupLine(line string) string {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "restore ") {
		if label, command, ok := strings.Cut(trimmed, ":"); ok {
			leading := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			return leading + furS.Render(label+":") + skyS.Render(command)
		}
	}
	if match := backupLinePattern.FindStringSubmatch(line); match != nil {
		return barkS.Render(match[1]) + match[2] + shadeS.Render(match[3]) +
			match[4] + shadeS.Render(match[5])
	}
	return fmtBackupFallback(line)
}

func fmtBackupFallback(line string) string {
	if strings.TrimSpace(line) == "no backups" || strings.TrimSpace(line) == "no stashes" {
		return shadeS.Render(line)
	}
	return formatFallbackLine(line)
}

func formatStashLine(line string) string {
	if match := stashLinePattern.FindStringSubmatch(line); match != nil {
		return barkS.Render(match[1]) + match[2] + textS.Render(match[3])
	}
	return formatFallbackLine(line)
}

// --- git messages ---------------------------------------------------------

func formatGitMessage(line string) string {
	trimmed := strings.TrimSpace(line)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(trimmed, "!") || strings.Contains(lower, "non-fast-forward") ||
		(strings.Contains(lower, "conflict") && !strings.Contains(lower, "no conflict")) {
		return honeyB.Render(line)
	}
	if strings.Contains(lower, "protected branch") {
		if index := strings.Index(line, "(protected branch)"); index >= 0 {
			return sproutS.Render(line[:index]) + honeyB.Render(line[index:])
		}
	}
	prefixes := []string{
		"Successfully pushed to remote", "Successfully pulled from remote",
		"Fetched from remote", "Switched to ", "switched to ",
		"created and switched to ", "renamed ", "deleted merged branch ",
		"force-deleted branch ", "stashed changes: ", "applied ", "popped ",
		"dropped ", "Stash ", "switched to ",
	}
	for _, prefix := range prefixes {
		if !strings.HasPrefix(trimmed, prefix) {
			continue
		}
		rest := strings.TrimPrefix(trimmed, prefix)
		if rest == "" {
			return sproutS.Render(line)
		}
		if strings.HasPrefix(prefix, "renamed ") {
			old, next, ok := strings.Cut(rest, " to ")
			if ok {
				return sproutS.Render(strings.TrimSuffix(line, rest)) + earS.Render(old) +
					furS.Render(" to ") + earS.Render(next)
			}
		}
		if strings.HasPrefix(prefix, "stashed changes: ") {
			return sproutS.Render(strings.TrimSuffix(line, rest)) + textS.Render(rest)
		}
		if strings.Contains(prefix, "branch ") || strings.HasPrefix(prefix, "Switched to") ||
			strings.HasPrefix(prefix, "switched to") || strings.HasPrefix(prefix, "created and switched to") {
			name, tail, _ := strings.Cut(rest, " ")
			return sproutS.Render(strings.TrimSuffix(line, rest)) + earS.Render(name) + textS.Render(tail)
		}
		return sproutS.Render(line)
	}
	if strings.Contains(lower, "error") || strings.Contains(lower, "failed") {
		return emberS.Render(line)
	}
	return formatFallbackLine(line)
}

// --- file tools -----------------------------------------------------------

var readSummaryPattern = regexp.MustCompile(`^(\s*)(\d+)(\s+lines?\s+)(\S+)(.*)$`)
var listDirPattern = regexp.MustCompile(`^(.+?)(\s+\((dir|file),(\s+\d+ bytes)\))$`)
var writeSuccessPattern = regexp.MustCompile(`^(\s*Successfully wrote .*? to )(.+?)(\s+\(created: .*\))$`)
var writeReadmePattern = regexp.MustCompile(`^(\s*wrote )(.+?)(\s+\(\d+ lines,.*)$`)

func formatReadFileLine(line string) string {
	if match := readSummaryPattern.FindStringSubmatch(line); match != nil {
		return match[1] + furS.Render(match[2]+match[3]) + skyS.Render(match[4]) + furS.Render(match[5])
	}
	return formatFallbackLine(line)
}

func formatListDirLine(line string) string {
	if match := listDirPattern.FindStringSubmatch(line); match != nil {
		name := textS.Render(match[1])
		if match[3] == "dir" || strings.HasSuffix(match[1], "/") {
			name = skyB.Render(match[1])
		}
		return name + shadeS.Render(match[2])
	}
	if strings.HasSuffix(strings.TrimSpace(line), "/") {
		return skyB.Render(line)
	}
	return formatFallbackLine(line)
}

func formatWriteLine(line string) string {
	if match := writeSuccessPattern.FindStringSubmatch(line); match != nil {
		return furS.Render(match[1]) + sproutS.Render(match[2]) + furS.Render(match[3])
	}
	if match := writeReadmePattern.FindStringSubmatch(line); match != nil {
		return furS.Render(match[1]) + sproutS.Render(match[2]) + furS.Render(match[3])
	}
	return formatFallbackLine(line)
}

// --- grep -----------------------------------------------------------------

var grepLinePattern = regexp.MustCompile(`^([^:]+):(\d+):(.*)$`)

func formatGrepLine(line string, args json.RawMessage) string {
	match := grepLinePattern.FindStringSubmatch(line)
	if match == nil {
		return formatFallbackLine(line)
	}
	return skyS.Render(match[1]) + furS.Render(":") + shadeS.Render(match[2]) +
		furS.Render(":") + highlightGrep(match[3], args)
}

func highlightGrep(text string, args json.RawMessage) string {
	var in struct {
		Pattern         string `json:"pattern"`
		CaseInsensitive bool   `json:"case_insensitive"`
	}
	_ = json.Unmarshal(args, &in)
	pattern := in.Pattern
	if pattern == "" {
		return textS.Render(text)
	}
	if in.CaseInsensitive {
		pattern = "(?i)" + pattern
	}
	expression, err := regexp.Compile(pattern)
	if err != nil {
		expression = regexp.MustCompile(regexp.QuoteMeta(in.Pattern))
		if in.CaseInsensitive {
			expression = regexp.MustCompile("(?i)" + regexp.QuoteMeta(in.Pattern))
		}
	}
	var out strings.Builder
	last := 0
	for _, loc := range expression.FindAllStringIndex(text, -1) {
		if loc[0] == loc[1] {
			continue
		}
		if loc[0] > last {
			out.WriteString(textS.Render(text[last:loc[0]]))
		}
		out.WriteString(grepHit.Render(text[loc[0]:loc[1]]))
		last = loc[1]
	}
	if last < len(text) {
		out.WriteString(textS.Render(text[last:]))
	}
	if out.Len() == 0 {
		return textS.Render(text)
	}
	return out.String()
}

// --- readme scan JSON -----------------------------------------------------

var (
	jsonTokenPattern = regexp.MustCompile(`"(?:\\.|[^"\\])*"|\b-?\d+(?:\.\d+)?\b|\b(?:true|false|null)\b`)
	jsonKeyPattern   = regexp.MustCompile(`^\s*:`)
)

func formatJSONLine(line string) string {
	if strings.TrimSpace(line) == "" {
		return ""
	}
	var out strings.Builder
	last := 0
	for _, loc := range jsonTokenPattern.FindAllStringIndex(line, -1) {
		if loc[0] > last {
			out.WriteString(shadeS.Render(line[last:loc[0]]))
		}
		token := line[loc[0]:loc[1]]
		switch {
		case strings.HasPrefix(token, `"`):
			if jsonKeyPattern.MatchString(line[loc[1]:]) {
				out.WriteString(barkS.Render(token))
			} else {
				out.WriteString(textS.Render(token))
			}
		case token == "true" || token == "false" || token == "null":
			out.WriteString(lavenderS.Render(token))
		default:
			out.WriteString(skyS.Render(token))
		}
		last = loc[1]
	}
	if last < len(line) {
		out.WriteString(shadeS.Render(line[last:]))
	}
	if out.Len() == 0 {
		return shadeS.Render(line)
	}
	return out.String()
}

// --- fallback -------------------------------------------------------------

var (
	fileTokenPattern = regexp.MustCompile(`[A-Za-z0-9_./-]+\.[A-Za-z0-9_]+|\b\d+\b`)
	separatorCell    = regexp.MustCompile(`^:?-{3,}:?$`)
)

func formatFallbackLine(line string) string {
	if line == "" {
		return ""
	}
	return styleMatches(line, fileTokenPattern, func(_ string) lipgloss.Style { return skyS }, shadeS)
}

func styleMatches(line string, pattern *regexp.Regexp, style func(string) lipgloss.Style, base lipgloss.Style) string {
	var out strings.Builder
	last := 0
	for _, loc := range pattern.FindAllStringIndex(line, -1) {
		if loc[0] > last {
			out.WriteString(base.Render(line[last:loc[0]]))
		}
		out.WriteString(style(line[loc[0]:loc[1]]).Render(line[loc[0]:loc[1]]))
		last = loc[1]
	}
	if last < len(line) {
		out.WriteString(base.Render(line[last:]))
	}
	if out.Len() == 0 {
		return base.Render(line)
	}
	return out.String()
}

func isSeparatorCell(cell string) bool { return separatorCell.MatchString(cell) }

var summaryTokenPattern = regexp.MustCompile(`[A-Za-z0-9_./-]+\.[A-Za-z0-9_]+|\b(?:true|false)\b|-?\b\d+(?:\.\d+)?\b`)

// styleToolSummary colours the compact argument suffix shown after a tool
// call: file-like paths in sky, booleans and numbers in lavender, the rest in
// fur.
func styleToolSummary(summary string) string {
	return styleMatches(summary, summaryTokenPattern, func(token string) lipgloss.Style {
		if token == "true" || token == "false" {
			return lavenderS
		}
		if token[0] == '-' || (token[0] >= '0' && token[0] <= '9') {
			return lavenderS
		}
		return skyS
	}, furS)
}

func readmeMode(args json.RawMessage) string {
	var in struct {
		Mode string `json:"mode"`
	}
	_ = json.Unmarshal(args, &in)
	return strings.TrimSpace(in.Mode)
}

func toolArgsSub(args json.RawMessage) string {
	var in struct {
		Sub    string `json:"sub"`
		Action string `json:"action"`
	}
	_ = json.Unmarshal(args, &in)
	if sub := strings.TrimSpace(in.Sub); sub != "" {
		return sub
	}
	return strings.TrimSpace(in.Action)
}

func gitOpsSub(args json.RawMessage) string {
	var in struct {
		Sub string `json:"sub"`
	}
	_ = json.Unmarshal(args, &in)
	return strings.TrimSpace(in.Sub)
}
