// toolfmt_review.go colours pull request reviews: the tool output and the
// approval card.
package render

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/cli/theme"
)

type (
	// ReviewCardData is the review card, filled by the app layer.
	ReviewCardData struct {
		Number                 int
		Event, Summary, Counts string
		Items                  []ReviewItem
	}
	// ReviewItem is one comment on the card.
	ReviewItem struct {
		Severity, Location, Body string
		Snippet                  []ReviewLine
	}
	// ReviewLine is one diff line around a comment.
	ReviewLine struct {
		Kind   byte
		Number int
		Text   string
	}
)

var reviewSeverities = []string{"blocker", "suggestion", "nit", "question"}

// ReviewAction reads the pr_review action argument.
func ReviewAction(args json.RawMessage) string {
	var in struct {
		Action string `json:"action"`
	}
	_ = json.Unmarshal(args, &in)
	return strings.TrimSpace(in.Action)
}

func reviewLabel(args json.RawMessage) string {
	return Sanitize(strings.TrimSpace("review " + ReviewAction(args)))
}

func severityTag(severity string) string {
	tag := "[" + severity + "]"
	switch severity {
	case "blocker":
		return theme.Styles.Ember.Bold(true).Render(tag)
	case "suggestion":
		return theme.Styles.Honey.Render(tag)
	case "question":
		return theme.Styles.ToolSky.Render(tag)
	}
	return theme.Styles.Fur.Render(tag)
}

// formatReviewLine colours one line of prepare or draft output.
func formatReviewLine(line string) string {
	for _, severity := range reviewSeverities {
		if rest, ok := strings.CutPrefix(line, "["+severity+"]"); ok {
			return severityTag(severity) + theme.Styles.ToolDim.Render(rest)
		}
	}
	switch {
	case strings.HasPrefix(line, "PR #"), strings.HasPrefix(line, "Draft "), strings.HasPrefix(line, "== "):
		return theme.Styles.TextBold.Render(line)
	case strings.HasPrefix(line, "Risk: high"):
		return theme.Styles.Ember.Render(line)
	case strings.HasPrefix(line, "Risk: "), strings.HasPrefix(line, "! "):
		return theme.Styles.Honey.Render(line)
	}
	return theme.Styles.ToolMeta.Render(line)
}

// ReviewCard renders a review awaiting approval. Long text is wrapped, never
// cut, so nothing is approved unseen.
func ReviewCard(card ReviewCardData, width int) []string {
	width = max(width, 20)
	wrap := func(indent, text string) []string {
		var out []string
		for _, line := range strings.Split(ansi.Wrap(Sanitize(text), width-len(indent), ""), "\n") {
			out = append(out, indent+line)
		}
		return out
	}
	event := theme.Styles.TextBold.Render(card.Event)
	if card.Event == "APPROVE" {
		event = theme.Styles.Honey.Bold(true).Render(card.Event)
	}
	out := []string{fmt.Sprintf("PR #%d · %s · %s", card.Number, event, Sanitize(card.Counts))}
	out = append(out, wrap("", card.Summary)...)
	for _, item := range card.Items {
		out = append(out, "", severityTag(item.Severity)+" "+theme.Styles.TextBold.Render(Sanitize(item.Location)))
		for _, line := range item.Snippet {
			out = append(out, reviewSnippetLine(line, width))
		}
		out = append(out, wrap("  ", item.Body)...)
	}
	return out
}

func reviewSnippetLine(line ReviewLine, width int) string {
	text := ansi.Truncate(Sanitize(strings.ReplaceAll(line.Text, "\t", "  ")), max(width-9, 10), "…")
	switch line.Kind {
	case '+':
		return diffAddedLine(line.Number, text)
	case '-':
		return diffDeletedLine(line.Number, text)
	}
	return diffContextLine(line.Number, text)
}
