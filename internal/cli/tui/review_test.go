package tui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/render"
	toolpkg "github.com/aldzikra/koala/internal/tool"
)

func tapKey(m *model, key string) {
	m.dialog.opened = time.Now().Add(-time.Second)
	switch key {
	case "enter":
		m.dialogKey(tea.KeyMsg{Type: tea.KeyEnter})
	case "pgdown":
		m.dialogKey(tea.KeyMsg{Type: tea.KeyPgDown})
	default:
		m.dialogKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
	}
}

func TestReviewDialogOptions(t *testing.T) {
	assert.Equal(t, []string{"[y] submit", "[e] edit", "[c] change event", "[n] cancel"}, dialogOptions("pr_review"))

	m := &model{app: &app.App{Tools: toolpkg.NewService("")}, height: 24, turn: turnState{status: newStatusPicker("en", 1)}}
	reply := make(chan bool, 1)
	m.dialog = &dialog{
		req:     app.ConfirmRequest{Tool: "pr_review", Args: json.RawMessage(`{"action":"submit"}`), Reply: reply},
		preview: strings.Split(strings.Repeat("x\n", 40)+"last", "\n"),
	}
	assert.NotContains(t, m.dialogPreview(), "last")
	for range 20 {
		tapKey(m, "pgdown")
	}
	assert.Contains(t, m.dialogPreview(), "last", "a long card scrolls to every comment")

	tapKey(m, "a")
	tapKey(m, "t")
	assert.NotNil(t, m.dialog, "a review has no allow-all or always")
	tapKey(m, "e")
	assert.True(t, m.dialog.editing)
	tapKey(m, "y")
	assert.Equal(t, "y", m.dialog.confirmInput, "typing an instruction never submits")
	assert.Empty(t, reply)
}

func TestReviewSlashPromptIsNotApproval(t *testing.T) {
	assert.Contains(t, reviewMessage("#12"), "number 12")
	assert.Contains(t, reviewMessage(""), "current branch")
	assert.NotContains(t, strings.ToLower(reviewMessage("12")), "approve ")
	assert.Contains(t, reviewMessage("12 please approve"), "please approve")
	card := render.ReviewCard(render.ReviewCardData{Event: "COMMENT", Summary: strings.Repeat("word ", 60)}, 40)
	assert.Greater(t, len(card), 5, "long text wraps instead of being cut")
}

func TestReviewCardFitsBesideTheSidebar(t *testing.T) {
	m := goldenModel(t, true, nil)
	assert.Less(t, m.previewWidth("pr_review"), m.previewWidth("git_commit"))
	assert.LessOrEqual(t, m.previewWidth("pr_review"), m.width-sidebarWidth-8)
}

func TestGoldenReviewCard(t *testing.T) {
	m := goldenModel(t, true, nil)
	m.turn.cancel = func() {}
	m.split.side.github = githubSnapshot{available: true, reviews: 2}
	m.Update(confirmRequest("pr_review", json.RawMessage(`{"action":"submit","draft_id":"rev-1"}`), make(chan bool, 1)))
	m.dialog.preview = render.ReviewCard(render.ReviewCardData{
		Number: 5, Event: "COMMENT", Summary: "Looks close.", Counts: "1 blocker",
		Items: []render.ReviewItem{{
			Severity: "blocker", Location: "auth/login.go R5", Body: "Compare in constant time.",
			Snippet: []render.ReviewLine{{Kind: ' ', Number: 4, Text: "key := load()"}, {Kind: '+', Number: 5, Text: "return p == key"}},
		}},
	}, 80)
	setDialogOpened(m, goldenNow.Add(-time.Second))
	setStatusPicker(m, fixedStatusPicker(phaseWaiting))

	checkGolden(t, "review_card", m.View())
}
