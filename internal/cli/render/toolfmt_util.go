package render

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/aldzikra/koala/internal/cli/theme"
)

var summaryTokenPattern = regexp.MustCompile(`[A-Za-z0-9_./-]+\.[A-Za-z0-9_]+|\b(?:true|false)\b|-?\b\d+(?:\.\d+)?\b`)

// styleToolSummary colours the compact argument suffix shown after a tool
// call: file-like paths in sky, booleans and numbers in lavender, the rest in
// fur.
func styleToolSummary(summary string) string {
	return styleMatches(summary, summaryTokenPattern, func(token string) lipgloss.Style {
		if token == "true" || token == "false" {
			return theme.Styles.ToolLav
		}
		if token[0] == '-' || (token[0] >= '0' && token[0] <= '9') {
			return theme.Styles.ToolLav
		}
		return theme.Styles.ToolSky
	}, theme.Styles.ToolMeta)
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

// GitOpsAction returns the concrete git_ops action.
func GitOpsAction(args json.RawMessage) string {
	var in struct {
		Action string `json:"action"`
	}
	_ = json.Unmarshal(args, &in)
	return strings.TrimSpace(in.Action)
}
