package render

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/aldzikra/koala/internal/cli/theme"
)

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
			out.WriteString(theme.Styles.ToolDim.Render(line[last:loc[0]]))
		}
		token := line[loc[0]:loc[1]]
		switch {
		case strings.HasPrefix(token, `"`):
			if jsonKeyPattern.MatchString(line[loc[1]:]) {
				out.WriteString(theme.Styles.ToolBark.Render(token))
			} else {
				out.WriteString(theme.Styles.Text.Render(token))
			}
		case token == "true" || token == "false" || token == "null":
			out.WriteString(theme.Styles.ToolLav.Render(token))
		default:
			out.WriteString(theme.Styles.ToolSky.Render(token))
		}
		last = loc[1]
	}
	if last < len(line) {
		out.WriteString(theme.Styles.ToolDim.Render(line[last:]))
	}
	if out.Len() == 0 {
		return theme.Styles.ToolDim.Render(line)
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
	return styleMatches(line, fileTokenPattern, func(_ string) lipgloss.Style { return theme.Styles.ToolSky }, theme.Styles.ToolDim)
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
