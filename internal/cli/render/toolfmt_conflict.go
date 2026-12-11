// toolfmt_conflict.go colours conflict output: ours, theirs, and the result.
package render

import (
	"encoding/json"
	"strings"

	"github.com/aldzikra/koala/internal/cli/theme"
)

func conflictLabel(args json.RawMessage) string {
	return Sanitize(strings.TrimSpace("merge " + ReviewAction(args) + " " + pathLabel(args, "")))
}

func formatResolveLine(line string) string {
	switch {
	case strings.HasPrefix(line, "ours> "):
		return theme.Styles.ToolSky.Render(line)
	case strings.HasPrefix(line, "theirs> "):
		return theme.Styles.ToolLavBold.Render(line)
	case strings.HasPrefix(line, "result> "):
		return theme.Styles.Sprout.Render(line)
	case strings.HasPrefix(line, "base> "), strings.HasPrefix(line, "  | "):
		return theme.Styles.Fur.Render(line)
	case strings.HasPrefix(line, "## "), strings.HasPrefix(line, "== "):
		return theme.Styles.TextBold.Render(line)
	case strings.HasPrefix(line, "! "):
		return theme.Styles.Honey.Render(line)
	case strings.HasPrefix(line, "FAIL "):
		return theme.Styles.Ember.Render(line)
	case strings.HasPrefix(line, "+"), strings.HasPrefix(line, "-"), strings.HasPrefix(line, "@@"):
		return formatDiffLine(line)
	}
	return theme.Styles.ToolMeta.Render(line)
}
