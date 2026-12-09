package render

import (
	"encoding/json"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/cli/theme"
)

// PreviewLines renders everything a tool is about to do, without the dialog
// gutter. File reads stay with the caller: oldContent is the current file body
// and oldOK reports whether it was read successfully and completely. For
// stage_hunks and unstage, oldContent carries the unified patch.
func PreviewLines(name string, args json.RawMessage, oldContent string, oldOK bool, width int) []string {
	lines := ConfirmLines(name, args)
	if len(lines) == 0 && (name == "git_push" || name == "git_pull") {
		lines = []string{"current branch · default remote"}
	}

	out := make([]string, 0, len(lines))
	for _, line := range lines {
		for _, wrapped := range strings.Split(ansi.Wrap(line, max(width, 20), ""), "\n") {
			if strings.HasPrefix(strings.TrimSpace(wrapped), "! ") {
				out = append(out, theme.Styles.Honey.Render(wrapped))
			} else {
				out = append(out, wrapped)
			}
		}
	}

	switch name {
	case "write_file":
		var in struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		_ = json.Unmarshal(args, &in)
		out = append(out, "")
		if !oldOK {
			out = append(out, theme.Styles.Fur.Render("full new content:"))
		}
		out = append(out, LineDiff(oldContent, in.Content)...)
	case "readme_generate":
		var in struct {
			Mode       string `json:"mode"`
			OutputPath string `json:"output_path"`
			Content    string `json:"content"`
		}
		_ = json.Unmarshal(args, &in)
		if in.Mode == "write" {
			out = append(out, "")
			if !oldOK {
				out = append(out, theme.Styles.Fur.Render("full new content:"))
			}
			out = append(out, LineDiff(oldContent, in.Content)...)
		}
	case "stage_hunks", "unstage":
		if oldContent != "" {
			out = append(out, "")
			out = append(out, UnifiedDiff(oldContent, width)...)
		}
	}
	return out
}

// Preview renders a tool preview inside the one-shot dialog gutter.
func Preview(name string, args json.RawMessage, oldContent string, oldOK bool, width int) string {
	body := strings.Join(PreviewLines(name, args, oldContent, oldOK, max(width-6, 20)), "\n")
	return "  " + theme.Styles.Fur.Render("│ ") + strings.ReplaceAll(body, "\n", "\n  "+theme.Styles.Fur.Render("│ "))
}
