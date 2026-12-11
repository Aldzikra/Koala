package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/internal/editplan"
	"github.com/aldzikra/koala/internal/review"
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
	if preview.Report != "" {
		for _, line := range render.FormatToolOutput(name, args, strings.TrimSpace(preview.Report)) {
			lines = append(lines, strings.Split(ansi.Wrap(line, width, ""), "\n")...)
		}
	}
	if preview.Review != nil {
		lines = append(lines, render.ReviewCard(reviewCard(*preview.Review), width)...)
	}
	return lines
}

// RequiresExplicitApproval reports whether a call must be confirmed even when
// every tool has been allowed.
func (a *App) RequiresExplicitApproval(name string, args json.RawMessage) bool {
	if a.Tools == nil {
		return false
	}
	t, ok := a.Tools.Get(name)
	return ok && tool.RequiresExplicitApproval(t, args)
}

func reviewCard(card review.Card) render.ReviewCardData {
	out := render.ReviewCardData{Number: card.Number, Event: card.Event, Summary: card.Summary, Counts: card.Counts}
	for _, item := range card.Items {
		view := render.ReviewItem{
			Severity: item.Severity, Body: item.Body,
			Location: fmt.Sprintf("%s %s%d", item.Path, item.Side[:1], item.Line),
		}
		for _, line := range item.Snippet {
			number := line.Right
			if line.Kind == '-' {
				number = line.Left
			}
			view.Snippet = append(view.Snippet, render.ReviewLine{Kind: line.Kind, Number: number, Text: line.Text})
		}
		out.Items = append(out.Items, view)
	}
	return out
}
