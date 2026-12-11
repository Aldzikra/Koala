package app

import (
	"context"
	"encoding/json"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/internal/editplan"
	"github.com/aldzikra/koala/internal/tool"
)

// toolPreview adds what a tool itself can say about the call before it runs,
// such as the .gitignore diff of security_check.
func (a *App) toolPreview(ctx context.Context, name string, args json.RawMessage, width int) []string {
	if a.Tools == nil {
		return nil
	}
	t, ok := a.Tools.Get(name)
	if !ok {
		return nil
	}
	previewer, ok := tool.PreviewerOf(t)
	if !ok {
		return nil
	}
	preview, err := previewer.Preview(ctx, args)
	if err != nil {
		return []string{theme.Styles.Honey.Render("! " + render.Sanitize(err.Error()))}
	}
	var lines []string
	for _, note := range preview.Notes {
		lines = append(lines, theme.Styles.ToolMeta.Render(render.Sanitize(note)))
	}
	if preview.Before != preview.After {
		patch := editplan.Unified(preview.Path, preview.Before, preview.After)
		lines = append(lines, render.UnifiedDiff(patch, width)...)
	}
	if preview.Patch != "" {
		lines = append(lines, render.UnifiedDiff(preview.Patch, width)...)
	}
	return lines
}
