package render

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/aldzikra/koala/internal/cli/theme"
)

// --- status ---------------------------------------------------------------

// FileStatus turns porcelain index/worktree codes into one display letter.
// staged reports a fully staged file; conflict reports an unmerged pair.
func FileStatus(index, work byte) (letter string, staged bool, conflict bool) {
	index, work = normalizeStatusCode(index), normalizeStatusCode(work)
	if index == '?' && work == '?' {
		return "U", false, false
	}
	if isConflictCode(index, work) {
		return "!", false, true
	}
	indexDirty := dirtyStatus(index)
	workDirty := dirtyStatus(work)
	switch {
	case indexDirty && workDirty:
		return "±" + statusLetter(work), false, false
	case workDirty:
		return statusLetter(work), false, false
	case indexDirty:
		return statusLetter(index), true, false
	}
	return "", false, false
}

func normalizeStatusCode(code byte) byte {
	if code == 0 || code == ' ' {
		return '.'
	}
	return code
}

func dirtyStatus(code byte) bool {
	return statusLetter(code) != ""
}

func statusLetter(code byte) string {
	switch code {
	case 'A', 'M', 'D', 'R', 'C', 'T':
		return string(code)
	}
	return ""
}

func isConflictCode(index, work byte) bool {
	switch string([]byte{index, work}) {
	case "UU", "AA", "DD", "AU", "UA", "DU", "UD":
		return true
	}
	return false
}

// FileStatusStyle renders a letter returned by FileStatus with its colour,
// underline for fully staged changes, and the ± marker for partial staging.
func FileStatusStyle(letter string, staged, conflict bool) string {
	prefix, body := "", letter
	if strings.HasPrefix(body, "±") && len(body) > len("±") {
		prefix, body = "±", body[len("±"):]
	}
	style := statusStyle(body, conflict)
	if staged {
		style = style.Underline(true)
	}
	if prefix == "" {
		return style.Render(body)
	}
	return theme.Styles.ToolDim.Render(prefix) + style.Render(body)
}

func statusStyle(letter string, conflict bool) lipgloss.Style {
	if conflict {
		return theme.Styles.DiffDel.Background(theme.Diff.DelBg)
	}
	switch letter {
	case "U":
		return theme.Styles.ToolOK
	case "A":
		return theme.Styles.DiffAdd
	case "M":
		return theme.Styles.DiffMod
	case "D":
		return theme.Styles.DiffDel
	case "R", "C":
		return theme.Styles.ToolSky
	}
	return theme.Styles.Text
}

func formatStatusLine(line string) string {
	if strings.TrimSpace(line) == "working tree clean" {
		return theme.Styles.DiffAdd.Render(line)
	}
	if len(line) < 3 || line[2] != ' ' {
		return formatFallbackLine(line)
	}
	letter, staged, conflict := FileStatus(line[0], line[1])
	if letter == "" {
		return formatFallbackLine(line)
	}
	return FileStatusStyle(letter, staged, conflict) + " " + styleStatusPath(line[3:])
}

func styleStatusPath(path string) string {
	if old, next, ok := strings.Cut(path, " -> "); ok {
		return theme.Styles.ToolDim.Render(old) + theme.Styles.ToolMeta.Render(" -> ") + theme.Styles.Text.Render(next)
	}
	return theme.Styles.Text.Render(path)
}

func styleSingleStatus(code string) string {
	if code == "" {
		return ""
	}
	if code[0] == '?' {
		return theme.Styles.ToolMeta.Render(code)
	}
	letter, _, conflict := FileStatus(code[0], '.')
	if letter == "" {
		return theme.Styles.Text.Render(code)
	}
	// A single diff status has no index/worktree pair, so it is not underlined.
	return FileStatusStyle(letter, false, conflict)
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
		return theme.Styles.ToolMeta.Render(match[1]) + theme.Styles.ToolMeta.Render(match[2]) +
			theme.Styles.DiffAdd.Render(match[3]) + match[4] + theme.Styles.DiffDel.Render(match[5]) +
			theme.Styles.ToolMeta.Render(match[6]) + theme.Styles.ToolMeta.Render(match[7])
	}
	if match := analyzeLinePattern.FindStringSubmatch(line); match != nil {
		out := styleSingleStatus(match[1]) + match[2] + styleCounts(match[3]) + match[4] +
			theme.Styles.Text.Render(match[5]) + match[6] + "[" + styleCategory(match[7]) + "]"
		if match[9] != "" {
			out += match[8] + "[" + styleFlags(match[9]) + "]"
		}
		return out
	}
	if strings.HasPrefix(line, "## ") {
		return theme.Styles.EarBold.Render(line)
	}
	if count := countPattern.FindStringIndex(line); count != nil && !strings.Contains(line, "file(s)") {
		return theme.Styles.ToolDim.Render(line[:count[0]]) + styleCounts(line[count[0]:count[1]]) + theme.Styles.ToolDim.Render(line[count[1]:])
	}
	return formatFallbackLine(line)
}

func styleCounts(text string) string {
	match := countPairPattern.FindStringSubmatch(text)
	if match == nil {
		return theme.Styles.DiffAdd.Render(text)
	}
	return theme.Styles.DiffAdd.Render(match[1]) + match[2] + theme.Styles.DiffDel.Render(match[3])
}

func styleCategory(name string) string {
	name = strings.TrimSpace(strings.Trim(name, "[]"))
	switch name {
	case "code":
		return theme.Styles.ToolSky.Render(name)
	case "test":
		return theme.Styles.ToolLav.Render(name)
	case "docs":
		return theme.Styles.ToolBark.Render(name)
	case "config", "deps":
		return theme.Styles.ToolWarn.Render(name)
	case "migration":
		return theme.Styles.ToolError.Render(name)
	}
	return theme.Styles.Text.Render(name)
}

func styleFlags(flags string) string {
	parts := strings.Split(flags, ", ")
	for i, flag := range parts {
		switch {
		case strings.HasPrefix(flag, "RISK:"):
			parts[i] = theme.Styles.DiffMod.Render(flag)
		case flag == "SECRET?":
			parts[i] = theme.Styles.DiffDel.Render(flag)
		default:
			parts[i] = theme.Styles.ToolDim.Render(flag)
		}
	}
	return strings.Join(parts, theme.Styles.ToolMeta.Render(", "))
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
			styled = theme.Styles.Rim.Render(trimmed)
		case countPattern.MatchString(trimmed):
			styled = styleCounts(trimmed)
		case isCategoryWord(trimmed):
			styled = styleCategory(trimmed)
		case i == 1:
			styled = theme.Styles.Text.Render(trimmed)
		default:
			styled = theme.Styles.ToolMetaBold.Render(trimmed)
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
