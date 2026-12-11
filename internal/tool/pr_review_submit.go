// pr_review_submit.go posts an approved draft, and takes the user's answers
// from the approval card.
package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/review"
	"github.com/aldzikra/koala/pkg/gh"
)

// DraftReviewer is the part of the approval card that changes the draft.
type DraftReviewer interface {
	// NextEvent switches to the next review event, on the user's behalf.
	NextEvent(raw json.RawMessage) error
	// Revise sends the draft back to the model with the user's instruction.
	Revise(raw json.RawMessage, instruction string) error
}

// ReviewerOf finds the DraftReviewer behind any wrapper around t.
func ReviewerOf(t Tool) (DraftReviewer, bool) {
	for {
		if r, ok := t.(DraftReviewer); ok {
			return r, true
		}
		wrapper, ok := t.(interface{ Unwrap() Tool })
		if !ok {
			return nil, false
		}
		t = wrapper.Unwrap()
	}
}

// lookup returns the draft and the event a submission would use. The caller
// holds the lock.
func (t *PRReviewTool) lookup(in prReviewArgs) (*storedDraft, string, error) {
	draft, ok := t.drafts[strings.TrimSpace(in.DraftID)]
	if !ok {
		return nil, "", fmt.Errorf("unknown draft_id %q", in.DraftID)
	}
	value := draft.event
	if value == "" {
		value = in.Event
	}
	if value == "" {
		value = draft.Event
	}
	event, err := reviewEvent(value)
	return draft, event, err
}

// NextEvent implements DraftReviewer. Only the user reaches it.
func (t *PRReviewTool) NextEvent(raw json.RawMessage) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	draft, event, err := t.lookup(decodeArgsLenient[prReviewArgs](raw))
	if err != nil {
		return err
	}
	next := map[string]string{
		gh.EventComment: gh.EventRequestChanges, gh.EventRequestChanges: gh.EventApprove, gh.EventApprove: gh.EventComment,
	}
	draft.event = next[event]
	return nil
}

// Revise implements DraftReviewer.
func (t *PRReviewTool) Revise(raw json.RawMessage, instruction string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	draft, _, err := t.lookup(decodeArgsLenient[prReviewArgs](raw))
	if err != nil {
		return err
	}
	draft.feedback = strings.TrimSpace(instruction)
	return nil
}

// Preview builds the approval card.
func (t *PRReviewTool) Preview(_ context.Context, raw json.RawMessage) (Preview, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	draft, event, err := t.lookup(decodeArgsLenient[prReviewArgs](raw))
	if err != nil {
		return Preview{}, err
	}
	card := &review.Card{Number: draft.pr.meta.Number, Event: event, Summary: draft.Summary, Counts: draft.Counts()}
	for _, c := range draft.Comments {
		card.Items = append(card.Items, review.CardItem{
			Path: c.Path, Line: c.Line, Side: c.Side, Severity: c.Severity, Body: c.Body,
			Snippet: review.Snippet(draft.pr.hunks, c),
		})
	}
	return Preview{Review: card}, nil
}

// take claims a draft for submission, so it cannot be posted twice.
func (t *PRReviewTool) take(ctx context.Context, in prReviewArgs) (*storedDraft, string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	draft, event, err := t.lookup(in)
	if err != nil {
		return nil, "", err
	}
	if feedback := draft.feedback; feedback != "" {
		draft.feedback = ""
		return nil, "", fmt.Errorf("not submitted. The user wants changes to %s: %s\nRevise it, call action=draft again, then submit", in.DraftID, feedback)
	}
	byUser := draft.event == gh.EventApprove || draft.approveAsked || asksApproval(userMessage(ctx))
	if event == gh.EventApprove && !byUser {
		return nil, "", errApproveNotAsked
	}
	delete(t.drafts, strings.TrimSpace(in.DraftID))
	return draft, event, nil
}

func (t *PRReviewTool) submit(ctx context.Context, in prReviewArgs) (Result, error) {
	draft, event, err := t.take(ctx, in)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	signature := ""
	if t.signature {
		signature = reviewSignature
	}
	url, err := t.client.CreateReview(ctx, draft.pr.meta.Number, draft.Submission(draft.pr.meta.HeadSHA, event, signature))
	if err != nil {
		t.mu.Lock()
		t.drafts[strings.TrimSpace(in.DraftID)] = draft
		t.mu.Unlock()
		return Result{Error: submitError(err).Error()}, nil
	}
	return Result{Content: strings.TrimSpace(fmt.Sprintf("Submitted %s review on PR #%d (%s) %s",
		event, draft.pr.meta.Number, draft.Counts(), url))}, nil
}

func submitError(err error) error {
	if strings.Contains(err.Error(), "your own pull request") {
		return errors.New("GitHub does not allow approving or requesting changes on your own pull request; submit it as COMMENT")
	}
	return err
}
