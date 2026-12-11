package render

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/aldzikra/koala/internal/cli/theme"
)

func undoLabel(args json.RawMessage) string {
	var in struct {
		Action string `json:"action"`
		ID     int64  `json:"id"`
	}
	_ = json.Unmarshal(args, &in)
	label := strings.TrimSpace(in.Action)
	if in.ID > 0 {
		label += " #" + strconv.FormatInt(in.ID, 10)
	}
	return Sanitize(label)
}

// formatUndoLine colours the status at the end of a journal line.
func formatUndoLine(line string) string {
	for _, status := range []struct {
		mark  string
		style lipgloss.Style
	}{
		{"✓ undoable", theme.Styles.ToolOK},
		{"✗ ", theme.Styles.ToolError},
		{"↶ undone", theme.Styles.ToolDim},
		{"↷ redoable", theme.Styles.ToolWarn},
	} {
		if at := strings.LastIndex(line, status.mark); at >= 0 && strings.HasPrefix(line, "#") {
			return theme.Styles.ToolMeta.Render(line[:at]) + status.style.Render(line[at:])
		}
	}
	return formatFallbackLine(line)
}
