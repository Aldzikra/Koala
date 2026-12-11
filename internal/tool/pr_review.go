// pr_review.go defines the pr_review tool: its schema, policy, and dispatch.
package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/aldzikra/koala/internal/codeinspect"
	"github.com/aldzikra/koala/internal/review"
	"github.com/aldzikra/koala/pkg/gh"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
)

const (
	reviewSignature = "\n\n— reviewed with koala"
	actionPrepare   = "prepare"
	actionDraft     = "draft"
	actionSubmit    = "submit"
)

type prepared struct {
	meta    gh.PRMeta
	anchors review.Anchors
	hunks   []review.Hunk
}

type storedDraft struct {
	review.Draft
	pr *prepared
	// approveAsked is set when the user's own message asked to approve.
	approveAsked bool
	// event and feedback are the user's answers on the approval card.
	event    string
	feedback string
}

// PRReviewTool reviews pull requests. Drafts live in memory for the session.
type PRReviewTool struct {
	spec
	client    *gh.Client
	gitClient *git.Client
	limits    codeinspect.Limits
	signature bool

	mu       sync.Mutex
	prepared map[int]*prepared
	last     int
	drafts   map[string]*storedDraft
	seq      int
}

// NewPRReview creates the pull request review tool.
func NewPRReview(client *gh.Client, gitClient *git.Client, limits codeinspect.Limits, signature bool) *PRReviewTool {
	return &PRReviewTool{
		spec: spec{
			name:        "pr_review",
			description: "Review a pull request: prepare reads it, draft validates your review against the diff, submit posts it after the user approves",
			confirm:     true,
			schema:      reviewSchema(),
		},
		client: client, gitClient: gitClient, limits: limits, signature: signature,
		prepared: map[int]*prepared{}, drafts: map[string]*storedDraft{},
	}
}

func reviewSchema() *llm.Schema {
	str := func(desc string) *llm.Schema { return &llm.Schema{Type: llm.SchemaString, Description: desc} }
	num := func(desc string) *llm.Schema { return &llm.Schema{Type: llm.SchemaInteger, Description: desc} }
	comment := &llm.Schema{
		Type: llm.SchemaObject,
		Properties: map[string]*llm.Schema{
			"path":       str("File path as shown by prepare"),
			"line":       num("Line number as shown by prepare"),
			"side":       {Type: llm.SchemaString, Enum: []string{review.SideRight, review.SideLeft}, Description: "RIGHT for R lines (default), LEFT for removed L lines"},
			"start_line": num("First line of a multi-line comment, same hunk"),
			"body":       str("Specific, actionable comment; may hold a ```suggestion``` block"),
			"severity":   {Type: llm.SchemaString, Enum: review.Severities},
		},
		Required: []string{"path", "line", "body", "severity"},
	}
	return &llm.Schema{
		Type: llm.SchemaObject,
		Properties: map[string]*llm.Schema{
			"action":   {Type: llm.SchemaString, Enum: []string{actionPrepare, actionDraft, actionSubmit}},
			"number":   num("Pull request number (default: the current branch's)"),
			"batch":    num("prepare: batch of a large diff, starting at 1"),
			"summary":  str("draft: overall review body"),
			"event":    {Type: llm.SchemaString, Enum: []string{gh.EventComment, gh.EventRequestChanges, gh.EventApprove}, Description: "APPROVE only when the user explicitly asked for it"},
			"comments": {Type: llm.SchemaArray, Items: comment},
			"draft_id": str("submit: id returned by draft"),
		},
		Required: []string{"action"},
	}
}

type prReviewArgs struct {
	Action   string           `json:"action"`
	Number   int              `json:"number"`
	Batch    int              `json:"batch"`
	Summary  string           `json:"summary"`
	Event    string           `json:"event"`
	Comments []review.Comment `json:"comments"`
	DraftID  string           `json:"draft_id"`
}

// NeedsConfirmation keeps prepare and draft approval-free.
func (t *PRReviewTool) NeedsConfirmation(raw json.RawMessage) bool {
	switch strings.TrimSpace(decodeArgsLenient[prReviewArgs](raw).Action) {
	case actionPrepare, actionDraft:
		return false
	}
	return true
}

// RequiresExplicitApproval makes every submission a fresh decision.
func (t *PRReviewTool) RequiresExplicitApproval(raw json.RawMessage) bool {
	return t.NeedsConfirmation(raw)
}

// Run dispatches a pr_review action.
func (t *PRReviewTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	in, err := decodeArgs[prReviewArgs](raw)
	if err != nil {
		return Result{}, err
	}
	handlers := map[string]func(context.Context, prReviewArgs) (Result, error){
		actionPrepare: t.prepare,
		actionDraft:   t.draft,
		actionSubmit:  t.submit,
	}
	handler, ok := handlers[strings.TrimSpace(in.Action)]
	if !ok {
		return Result{Error: fmt.Sprintf("unknown action %q", in.Action)}, nil
	}
	return handler(ctx, in)
}
