package render

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/aldzikra/koala/internal/cli/theme"
)

// --- file tools -----------------------------------------------------------

var readSummaryPattern = regexp.MustCompile(`^(\s*)(\d+)(\s+lines?\s+)(\S+)(.*)$`)
var listDirPattern = regexp.MustCompile(`^(.+?)(\s+\((dir|file),(\s+\d+ bytes)\))$`)
var writeSuccessPattern = regexp.MustCompile(`^(\s*Successfully wrote .*? to )(.+?)(\s+\(created: .*\))$`)
var writeReadmePattern = regexp.MustCompile(`^(\s*wrote )(.+?)(\s+\(\d+ lines,.*)$`)

func formatReadFileLine(line string) string {
	if match := readSummaryPattern.FindStringSubmatch(line); match != nil {
		return match[1] + theme.Styles.ToolMeta.Render(match[2]+match[3]) + theme.Styles.ToolSky.Render(match[4]) + theme.Styles.ToolMeta.Render(match[5])
	}
	return formatFallbackLine(line)
}

func formatListDirLine(line string) string {
	if match := listDirPattern.FindStringSubmatch(line); match != nil {
		name := theme.Styles.Text.Render(match[1])
		if match[3] == "dir" || strings.HasSuffix(match[1], "/") {
			name = theme.Styles.ToolSkyBold.Render(match[1])
		}
		return name + theme.Styles.ToolDim.Render(match[2])
	}
	if strings.HasSuffix(strings.TrimSpace(line), "/") {
		return theme.Styles.ToolSkyBold.Render(line)
	}
	return formatFallbackLine(line)
}

func formatWriteLine(line string) string {
	if match := writeSuccessPattern.FindStringSubmatch(line); match != nil {
		return theme.Styles.ToolMeta.Render(match[1]) + theme.Styles.ToolOK.Render(match[2]) + theme.Styles.ToolMeta.Render(match[3])
	}
	if match := writeReadmePattern.FindStringSubmatch(line); match != nil {
		return theme.Styles.ToolMeta.Render(match[1]) + theme.Styles.ToolOK.Render(match[2]) + theme.Styles.ToolMeta.Render(match[3])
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
	return theme.Styles.ToolSky.Render(match[1]) + theme.Styles.ToolMeta.Render(":") + theme.Styles.ToolDim.Render(match[2]) +
		theme.Styles.ToolMeta.Render(":") + highlightGrep(match[3], args)
}

func highlightGrep(text string, args json.RawMessage) string {
	var in struct {
		Pattern         string `json:"pattern"`
		CaseInsensitive bool   `json:"case_insensitive"`
	}
	_ = json.Unmarshal(args, &in)
	pattern := in.Pattern
	if pattern == "" {
		return theme.Styles.Text.Render(text)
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
			out.WriteString(theme.Styles.Text.Render(text[last:loc[0]]))
		}
		out.WriteString(theme.Styles.GrepHit.Render(text[loc[0]:loc[1]]))
		last = loc[1]
	}
	if last < len(text) {
		out.WriteString(theme.Styles.Text.Render(text[last:]))
	}
	if out.Len() == 0 {
		return theme.Styles.Text.Render(text)
	}
	return out.String()
}
