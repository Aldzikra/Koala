package render

import (
	"regexp"
	"strings"

	"github.com/aldzikra/koala/internal/cli/theme"
)

// --- status ---------------------------------------------------------------

func formatStatusLine(line string) string {
	if strings.TrimSpace(line) == "working tree clean" {
		return theme.Styles.DiffAdd.Render(line)
	}
	if len(line) < 3 || line[2] != ' ' {
		return formatFallbackLine(line)
	}
	code, path := line[:2], line[3:]
	return styleStatusCode(code) + " " + styleStatusPath(path)
}

func styleStatusCode(code string) string {
	if len(code) < 2 {
		return theme.Styles.ToolMeta.Render(code)
	}
	x, y := code[0], code[1]
	if x == '?' && y == '?' {
		return theme.Styles.ToolMeta.Render(code)
	}
	if isConflictCode(x, y) {
		return theme.Styles.DiffDel.Render(code)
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
		return theme.Styles.ToolMeta.Render("?")
	}
	return theme.Styles.DiffAdd.Render(string(c))
}

func styleStatusWork(c byte) string {
	switch c {
	case ' ', '.':
		return string(c)
	case '?':
		return theme.Styles.ToolMeta.Render("?")
	case 'M':
		return theme.Styles.DiffMod.Render("M")
	case 'D':
		return theme.Styles.DiffDel.Render("D")
	}
	return theme.Styles.DiffMod.Render(string(c))
}

func styleStatusPath(path string) string {
	if old, next, ok := strings.Cut(path, " -> "); ok {
		return theme.Styles.ToolDim.Render(old) + theme.Styles.ToolMeta.Render(" -> ") + theme.Styles.Text.Render(next)
	}
	return theme.Styles.Text.Render(path)
}

func styleSingleStatus(code string) string {
	switch code {
	case "A":
		return theme.Styles.DiffAdd.Render(code)
	case "M", "R", "C":
		return theme.Styles.DiffMod.Render(code)
	case "D", "U":
		return theme.Styles.DiffDel.Render(code)
	case "?":
		return theme.Styles.ToolMeta.Render(code)
	}
	return theme.Styles.Text.Render(code)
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
