package render

import (
	"encoding/json"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/aldzikra/koala/internal/cli/theme"
)

func securityLabel(args json.RawMessage) string {
	var in struct {
		Action string `json:"action"`
	}
	_ = json.Unmarshal(args, &in)
	return Sanitize(strings.TrimSpace("security " + in.Action))
}

// formatSecurityLine styles one line of a findings report.
func formatSecurityLine(line string) string {
	trimmed := strings.TrimSpace(line)
	indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
	if strings.HasPrefix(trimmed, "fix: ") {
		return indent + theme.Styles.ToolMeta.Render(trimmed)
	}
	for _, severity := range []struct {
		label string
		style lipgloss.Style
	}{
		{"critical", theme.Styles.DiffDel},
		{"warning", theme.Styles.ToolWarn},
		{"info", theme.Styles.ToolDim},
	} {
		rest, ok := strings.CutPrefix(trimmed, severity.label+"  ")
		if !ok {
			continue
		}
		location, detail, _ := strings.Cut(rest, "  ")
		return indent + severity.style.Render(severity.label) + "  " +
			theme.Styles.ToolSky.Render(location) + "  " + theme.Styles.Text.Render(detail)
	}
	if strings.HasPrefix(trimmed, "security scan:") || strings.HasPrefix(trimmed, "manual steps") {
		return indent + theme.Styles.ToolMetaBold.Render(trimmed)
	}
	return formatFallbackLine(line)
}
