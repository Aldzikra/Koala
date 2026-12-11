// review.go is the approval card of a pull request review and the sidebar's
// pending review requests.
package tui

import (
	"context"
	"slices"
	"time"

	toolpkg "github.com/aldzikra/koala/internal/tool"
	"github.com/aldzikra/koala/pkg/gh"
)

const reviewTool = "pr_review"

// reviewOptions are the answers of the submit card, in dialog order.
var reviewOptions = []string{"[y] submit", "[e] edit", "[c] change event", "[n] cancel"}

// revise hands the user's instruction to the tool behind the card.
func (m *model) revise(instruction string) bool {
	if card, ok := capability[toolpkg.DraftReviewer](m); ok {
		return card.Revise(m.dialog.req.Args, instruction) == nil
	}
	card, ok := capability[toolpkg.ConflictCard](m)
	return ok && card.Revise(m.dialog.req.Args, instruction) == nil
}

func (m *model) nextReviewEvent() {
	if card, ok := capability[toolpkg.DraftReviewer](m); ok && card.NextEvent(m.dialog.req.Args) == nil {
		m.refreshCard()
	}
}

// reviewsRequested counts reviews waiting for the user, unless the current
// branch is the user's own pull request.
func reviewsRequested(ctx context.Context, client *gh.Client, current int) int {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	count, err := client.ReviewRequested(ctx)
	if err != nil || count == 0 {
		return 0
	}
	if current > 0 {
		mine, err := client.PRList(ctx, gh.PRListOptions{Author: "@me", Limit: 100})
		if err != nil || slices.ContainsFunc(mine, func(pr gh.PullRequest) bool { return pr.Number == current }) {
			return 0
		}
	}
	return count
}

// reviewSteps are the PLAN items of each pr_review action.
var reviewSteps = map[string][]string{
	"prepare": {"fetch PR", "inspect changes"},
	"draft":   {"draft review"},
	"submit":  {"submit review"},
}

func (m *model) planReviewCall(tool, action string) {
	if tool != reviewTool {
		return
	}
	for _, step := range reviewSteps[action] {
		m.setPlan(step, planNow)
	}
}

func (m *model) planReviewResult(tool, action string, failed bool) {
	if tool != reviewTool {
		return
	}
	for _, step := range reviewSteps[action] {
		m.setState(step, resultState(failed))
	}
}
