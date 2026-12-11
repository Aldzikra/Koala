// pr_review_draft.go validates and stores the model's review.
package tool

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/aldzikra/koala/internal/review"
	"github.com/aldzikra/koala/pkg/gh"
)

var (
	approvePattern = regexp.MustCompile(`(?i)\b(approve[ds]?|approval|di-?approve|setujui)\b`)
	negatedApprove = regexp.MustCompile(`(?i)\b(don'?t|do not|never|not|no|without|jangan|tanpa|bukan)\s+(\w+\s+){0,2}(auto-?)?(approve|approval|di-?approve|setujui)`)
)

// asksApproval reports whether the user's message asks for an approval.
func asksApproval(message string) bool {
	return approvePattern.MatchString(negatedApprove.ReplaceAllString(message, " "))
}

var errApproveNotAsked = errors.New("APPROVE needs an explicit request from the user; use COMMENT or REQUEST_CHANGES")

func reviewEvent(value string) (string, error) {
	event := strings.ToUpper(strings.TrimSpace(value))
	if event == "" {
		return gh.EventComment, nil
	}
	if !slices.Contains([]string{gh.EventComment, gh.EventRequestChanges, gh.EventApprove}, event) {
		return "", fmt.Errorf("unknown event %q", value)
	}
	return event, nil
}

func (t *PRReviewTool) draft(ctx context.Context, in prReviewArgs) (Result, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	number := in.Number
	if number <= 0 {
		number = t.last
	}
	pr, ok := t.prepared[number]
	if !ok {
		return Result{Error: "call action=prepare for this pull request first"}, nil
	}
	event, err := reviewEvent(in.Event)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	asked := asksApproval(userMessage(ctx))
	if event == gh.EventApprove && !asked {
		return Result{Error: errApproveNotAsked.Error()}, nil
	}
	comments, problems := review.Comments(pr.anchors, in.Comments)
	if len(problems) > 0 {
		return Result{Error: "draft not saved, fix these and send the whole draft again:\n" + strings.Join(problems, "\n")}, nil
	}
	if strings.TrimSpace(in.Summary) == "" {
		return Result{Error: "summary is required"}, nil
	}
	t.seq++
	id := fmt.Sprintf("rev-%d", t.seq)
	draft := &storedDraft{
		Draft: review.Draft{Summary: strings.TrimSpace(in.Summary), Event: event, Comments: comments},
		pr:    pr, approveAsked: asked,
	}
	t.drafts[id] = draft
	return truncated(formatDraft(id, draft)), nil
}

// formatDraft is read by the model and coloured by render.
func formatDraft(id string, d *storedDraft) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Draft %s · PR #%d · %s · %s\n", id, d.pr.meta.Number, d.Event, d.Counts())
	fmt.Fprintf(&b, "Summary: %s\n", d.Summary)
	sorted := slices.Clone(d.Comments)
	slices.SortStableFunc(sorted, func(a, b review.Comment) int { return strings.Compare(a.Path, b.Path) })
	path := ""
	for _, c := range sorted {
		if c.Path != path {
			path = c.Path
			fmt.Fprintf(&b, "\n== %s\n", path)
		}
		fmt.Fprintf(&b, "[%s] %s%d: %s\n", c.Severity, c.Side[:1], c.Line, strings.ReplaceAll(c.Body, "\n", "\n    "))
	}
	b.WriteString("\nNot submitted yet. Call action=submit with this draft_id to show the user the approval card.\n")
	return b.String()
}
