// github_pr.go implements pull request actions for github_ops.
package tool

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/aldzikra/koala/pkg/gh"
	"github.com/aldzikra/koala/pkg/git"
)

func (t *GitHubOpsTool) prStatus(ctx context.Context, in githubOpsArgs) (Result, error) {
	ref := ""
	if in.Number > 0 {
		ref = strconv.Itoa(in.Number)
	}
	pr, err := t.client.PRView(ctx, ref)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return truncated(formatPR(pr)), nil
}

func (t *GitHubOpsTool) prList(ctx context.Context, in githubOpsArgs) (Result, error) {
	list, err := t.client.PRList(ctx, gh.PRListOptions{
		State:  in.State,
		Author: in.Author,
		Limit:  in.Limit,
	})
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return truncated(formatPRList(list)), nil
}

func (t *GitHubOpsTool) prCreate(ctx context.Context, in githubOpsArgs) (Result, error) {
	if err := requireName(in.Title, "pull request title"); err != nil {
		return Result{Error: err.Error()}, nil
	}
	head, base, err := t.createBranches(ctx, in)
	if err != nil {
		var blocked *headBlockedError
		if errors.As(err, &blocked) {
			return Result{Error: t.branchSuggestion(ctx, blocked)}, nil
		}
		return Result{Error: err.Error()}, nil
	}
	if err := t.ensurePushed(ctx, head); err != nil {
		return Result{Error: fmt.Sprintf("push %s before opening the pull request: %v", head, err)}, nil
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		body = t.summaryBody(ctx, base)
	}
	pr, err := t.client.PRCreate(ctx, gh.PRCreateOptions{
		Title: in.Title, Body: body, Head: head, Base: base, Draft: in.Draft,
		Reviewers: in.Reviewers, Labels: in.Labels,
	})
	if err != nil {
		if timedOut, reason := createInterrupted(err); timedOut {
			return Result{Error: t.reportCreateResult(head, reason, err)}, nil
		}
		return Result{Error: err.Error()}, nil
	}
	return truncated("opened pull request\n" + formatPR(pr)), nil
}

// createInterrupted reports whether a create failed because the user pressed
// Esc or the gh call hit its timeout, both of which mean the PR may exist.
func createInterrupted(err error) (bool, string) {
	switch {
	case errors.Is(err, context.Canceled):
		return true, "was interrupted"
	case errors.Is(err, context.DeadlineExceeded):
		return true, "timed out"
	default:
		return false, ""
	}
}

// reportCreateResult rechecks the same head after an interrupt or timeout so a
// pull request that gh already created is not reported as a failure.
func (t *GitHubOpsTool) reportCreateResult(head, reason string, cause error) string {
	timeout := t.client.Timeout()
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	pr, err := t.client.OpenPR(ctx, head)
	if err == nil && pr != nil {
		return fmt.Sprintf("pull request creation %s, but #%d is already open: %s",
			reason, pr.Number, pr.URL)
	}
	return fmt.Sprintf("pull request creation %s; check `gh pr list --head %s` before retrying: %v",
		reason, head, cause)
}

func (t *GitHubOpsTool) createBranches(ctx context.Context, in githubOpsArgs) (string, string, error) {
	snapshot, err := t.gitClient.StatusSnapshot(ctx)
	if err != nil {
		return "", "", err
	}
	head := strings.TrimSpace(in.Head)
	if head == "" {
		head = strings.TrimSpace(snapshot.Branch)
	}
	if head == "" || head == "(detached)" {
		return "", "", fmt.Errorf("cannot open a pull request from a detached HEAD; pass head")
	}
	base := strings.TrimSpace(in.Base)
	if base == "" && strings.TrimSpace(snapshot.Base) != head {
		base = strings.TrimSpace(snapshot.Base)
	}
	if base == "" {
		// The GitHub default branch is the real target; a local main/master
		// guess is only a fallback for repositories without a remote.
		if name, err := t.client.DefaultBranch(ctx); err == nil {
			base = strings.TrimSpace(name)
		}
	}
	if base == "" {
		base = t.fallbackBase(ctx, head)
	}
	if t.opts.protected(head) {
		return "", "", &headBlockedError{head: head, base: base, protected: true}
	}
	if head == base {
		return "", "", &headBlockedError{head: head, base: base}
	}
	return head, base, nil
}

// fallbackBase picks main or master when the upstream branch is the head
// itself, which happens on feature branches pushed with -u.
func (t *GitHubOpsTool) fallbackBase(ctx context.Context, head string) string {
	for _, candidate := range []string{"main", "master"} {
		if candidate == head {
			continue
		}
		if _, err := t.gitClient.MergeBase(ctx, candidate, "HEAD"); err == nil {
			return candidate
		}
	}
	return "main"
}

func (t *GitHubOpsTool) ensurePushed(ctx context.Context, head string) error {
	snapshot, err := t.gitClient.StatusSnapshot(ctx)
	if err != nil {
		return err
	}
	current, _ := t.gitClient.CurrentBranch(ctx)
	if snapshot.Upstream != "" && current == head {
		return nil
	}
	return t.gitClient.Push(ctx, git.PushOptions{Remote: "origin", Branch: head, SetUpstream: true})
}

func (t *GitHubOpsTool) summaryBody(ctx context.Context, base string) string {
	summary := &GitOpsTool{gitClient: t.gitClient}
	_, logs, stats, diff, err := summary.prInputs(ctx, base)
	if err != nil {
		return ""
	}
	return renderPRSummary(base, logs, stats, diff)
}

func (t *GitHubOpsTool) prComments(ctx context.Context, in githubOpsArgs) (Result, error) {
	number, err := githubNumber(in.Number)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	comments, err := t.client.ReviewComments(ctx, number)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return truncated(formatComments(comments)), nil
}

func (t *GitHubOpsTool) prComment(ctx context.Context, in githubOpsArgs) (Result, error) {
	number, err := githubNumber(in.Number)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if strings.TrimSpace(in.Comment) == "" {
		return Result{Error: "comment is required"}, nil
	}
	if err := t.client.PRComment(ctx, number, in.Comment); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: fmt.Sprintf("commented on #%d", number)}, nil
}

func (t *GitHubOpsTool) prReady(ctx context.Context, in githubOpsArgs) (Result, error) {
	number, err := githubNumber(in.Number)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if err := t.client.PRReady(ctx, number); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: fmt.Sprintf("marked #%d ready for review", number)}, nil
}

func (t *GitHubOpsTool) prMerge(ctx context.Context, in githubOpsArgs) (Result, error) {
	number, err := githubNumber(in.Number)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	pr, err := t.client.PRView(ctx, strconv.Itoa(number))
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if blocked := mergeBlockers(pr); len(blocked) > 0 {
		if !in.ForceChecks || strings.TrimSpace(in.ConfirmText) != strconv.Itoa(number) {
			return Result{Error: fmt.Sprintf(
				"merge of #%d is blocked: %s; set force_checks=true and confirm_text=%d to override",
				number, strings.Join(blocked, "; "), number)}, nil
		}
	}
	method := strings.TrimSpace(in.Method)
	if method == "" {
		method = t.opts.DefaultMerge
	}
	if err := t.client.PRMerge(ctx, number, method, false); err != nil {
		return Result{Error: err.Error()}, nil
	}
	message := fmt.Sprintf("merged #%d with %s", number, method)
	if in.DeleteBranch {
		message += "\n" + t.cleanupAfterMerge(ctx, pr.HeadRefName)
	}
	return truncated(message + "\n" + formatPR(pr)), nil
}

func mergeBlockers(pr *gh.PullRequest) []string {
	var blocked []string
	if failed := failedChecks(pr.Checks); len(failed) > 0 {
		blocked = append(blocked, "failing checks: "+strings.Join(failed, ", "))
	}
	if !strings.EqualFold(pr.ReviewDecision, "APPROVED") {
		blocked = append(blocked, "review is not approved")
	}
	return blocked
}

func failedChecks(checks []gh.Check) []string {
	var failed []string
	for _, check := range checks {
		if checkFailed(check.Conclusion) {
			failed = append(failed, blank(check.Name, "check"))
		}
	}
	return failed
}

func checkFailed(conclusion string) bool {
	switch strings.ToUpper(conclusion) {
	case "FAILURE", "FAIL", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE":
		return true
	default:
		return false
	}
}

func githubNumber(number int) (int, error) {
	if number <= 0 {
		return 0, fmt.Errorf("number is required")
	}
	return number, nil
}
