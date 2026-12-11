// review.go is the approval card of a pull request review and the sidebar's
// pending review requests.
package tui

import (
	"context"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/internal/cli/theme"
	toolpkg "github.com/aldzikra/koala/internal/tool"
	"github.com/aldzikra/koala/pkg/gh"
)

const reviewTool = "pr_review"

// reviewOptions are the answers of the submit card, in dialog order.
var reviewOptions = []string{"[y] submit", "[e] edit", "[c] change event", "[n] cancel"}

const (
	reviewSubmit = iota
	reviewEdit
	reviewEvent
	reviewCancel
)

// reviewKey handles the submit card. "Always" and "allow all" do not exist
// here: every submission is its own decision.
func (m *model) reviewKey(msg tea.KeyMsg) tea.Cmd {
	d := m.dialog
	if d.editing {
		return m.reviewInstruction(msg)
	}
	switch msg.String() {
	case "pgup", "ctrl+u":
		d.scroll = max(d.scroll-m.dialogHeight()/2, 0)
	case "pgdown", "ctrl+d":
		d.scroll = min(d.scroll+m.dialogHeight()/2, max(len(d.preview)-m.dialogHeight(), 0))
	case "up", "ctrl+p", "k":
		d.cursor = (d.cursor + len(reviewOptions) - 1) % len(reviewOptions)
	case "down", "ctrl+n", "j", "tab":
		d.cursor = (d.cursor + 1) % len(reviewOptions)
	case "enter":
		return m.reviewChoice(d.cursor)
	case "y":
		return m.reviewChoice(reviewSubmit)
	case "e":
		return m.reviewChoice(reviewEdit)
	case "c":
		return m.reviewChoice(reviewEvent)
	case "n", "esc", "ctrl+c":
		return m.reviewChoice(reviewCancel)
	}
	return nil
}

func (m *model) reviewChoice(choice int) tea.Cmd {
	switch choice {
	case reviewSubmit:
		return m.answer(0)
	case reviewEdit:
		m.dialog.editing, m.dialog.confirmInput = true, ""
	case reviewEvent:
		m.nextReviewEvent()
	case reviewCancel:
		return m.answer(3)
	}
	return nil
}

// reviewInstruction collects what the user wants changed. Entering it lets
// the call run, which then returns the instruction instead of submitting.
func (m *model) reviewInstruction(msg tea.KeyMsg) tea.Cmd {
	d := m.dialog
	switch msg.String() {
	case "esc", "ctrl+c":
		d.editing, d.confirmInput = false, ""
	case "enter":
		reviewer, ok := m.reviewer()
		if !ok || d.confirmInput == "" || reviewer.Revise(d.req.Args, d.confirmInput) != nil {
			return nil
		}
		return m.answer(0)
	case "backspace":
		if runes := []rune(d.confirmInput); len(runes) > 0 {
			d.confirmInput = string(runes[:len(runes)-1])
		}
	default:
		switch msg.Type {
		case tea.KeyRunes:
			d.confirmInput += string(msg.Runes)
		case tea.KeySpace:
			d.confirmInput += " "
		}
	}
	return nil
}

func (m *model) reviewer() (toolpkg.DraftReviewer, bool) {
	if m.app.Tools == nil {
		return nil, false
	}
	t, ok := m.app.Tools.Get(reviewTool)
	if !ok {
		return nil, false
	}
	return toolpkg.ReviewerOf(t)
}

func (m *model) nextReviewEvent() {
	reviewer, ok := m.reviewer()
	if !ok || reviewer.NextEvent(m.dialog.req.Args) != nil {
		return
	}
	m.dialog.preview = m.app.PreviewLines(m.ctx, m.dialog.req.Tool, m.dialog.req.Args, m.previewWidth(reviewTool))
}

// previewWidth is the room a preview line has inside the card. The review card
// wraps its text, so it must account for the sidebar or lines get cut.
func (m *model) previewWidth(tool string) int {
	width := m.width
	if tool == reviewTool && m.split.enabled && m.sidebarVisible() {
		width -= sidebarWidth + 4
	}
	return max(min(width, 96), 40) - 6
}

// dialogHeight is how many preview lines the review card shows at once, leaving
// room for the options and the screen around them.
func (m *model) dialogHeight() int { return max(m.height-18, 4) }

// dialogPreview windows a long review card; other dialogs show everything.
func (m *model) dialogPreview() []string {
	d := m.dialog
	if d.req.Tool != reviewTool {
		return d.preview
	}
	height := m.dialogHeight()
	var out []string
	if len(d.preview) <= height {
		out = append(out, d.preview...)
	} else {
		start := min(d.scroll, len(d.preview)-height)
		out = append(out, d.preview[start:start+height]...)
		out = append(out, theme.Styles.Honey.Render("lines "+itoa(start+1)+"-"+itoa(start+height)+" of "+itoa(len(d.preview))+" · pgup/pgdn"))
	}
	if d.editing {
		out = append(out, "", theme.Styles.Honey.Render("what should change? enter to send, esc to go back"), "> "+d.confirmInput+"▏")
	}
	return out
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
