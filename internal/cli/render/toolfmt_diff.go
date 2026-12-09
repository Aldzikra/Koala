package render

import (
	"strings"

	"github.com/aldzikra/koala/internal/cli/theme"
)

// --- diff -----------------------------------------------------------------

var diffMetadata = []string{
	"diff --git", "index ", "--- ", "+++ ", "new file mode", "deleted file mode",
	"similarity index", "rename from", "rename to", "old mode", "new mode",
}

func formatDiffLine(line string) string {
	if line == "" {
		return ""
	}
	if colored, ok := formatDiffLineNumber(line); ok {
		return colored
	}
	for _, prefix := range diffMetadata {
		if strings.HasPrefix(line, prefix) {
			return theme.Styles.TextBold.Render(line)
		}
	}
	return formatDiffBody(line)
}

func formatDiffLineNumber(line string) (string, bool) {
	if !strings.HasPrefix(line, "#") {
		return "", false
	}
	index := 1
	for index < len(line) && line[index] >= '0' && line[index] <= '9' {
		index++
	}
	if index <= 1 {
		return "", false
	}
	prefix, rest := line[:index], line[index:]
	space := ""
	if strings.HasPrefix(rest, " ") {
		space, rest = " ", rest[1:]
	}
	return theme.Styles.ToolGitBold.Render(prefix) + space + formatDiffLine(rest), true
}

func formatDiffBody(line string) string {
	switch {
	case strings.HasPrefix(line, "@@"):
		return formatHunkHeader(line)
	case strings.HasPrefix(line, `\ No newline`):
		return theme.Styles.ToolDimItalic.Render(line)
	case strings.HasPrefix(line, "+"):
		return theme.Styles.DiffAddLine.Render(line)
	case strings.HasPrefix(line, "-"):
		return theme.Styles.DiffDelLine.Render(line)
	case strings.HasPrefix(line, " "):
		return theme.Styles.ToolDim.Render(line)
	}
	return theme.Styles.ToolDim.Render(line)
}

func formatHunkHeader(line string) string {
	if end := strings.Index(line[2:], "@@"); end >= 0 {
		end += 4
		return theme.Styles.DiffHunk.Render(line[:end]) + theme.Styles.ToolMeta.Render(line[end:])
	}
	return theme.Styles.DiffHunk.Render(line)
}
