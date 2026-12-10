// branch_cleanup.go deletes branches whose pull request GitHub reports as
// merged. It is the only way Koala deletes a remote branch.
package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/aldzikra/koala/pkg/gh"
)

const cleanupRemote = "origin"

// cleanupPlan is one verified deletion. An empty tip means that side is
// already gone or was not requested.
type cleanupPlan struct {
	branch    string
	base      string
	pr        int
	localTip  string
	remoteTip string
}

func (p cleanupPlan) describe() string {
	var steps []string
	if p.remoteTip != "" {
		steps = append(steps, "delete "+cleanupRemote+"/"+p.branch+" at "+shortHash(p.remoteTip))
	}
	if p.localTip != "" {
		steps = append(steps, "delete local "+p.branch+" at "+shortHash(p.localTip)+" (git branch -D, backup ref kept)")
	}
	return fmt.Sprintf("PR #%d merged into %s: %s", p.pr, p.base, strings.Join(steps, "; "))
}

// forbidden refuses the default and protected branches.
func (t *GitHubOpsTool) forbidden(ctx context.Context, branch string) error {
	if t.opts.protected(branch) {
		return fmt.Errorf("branch %q is protected", branch)
	}
	defaultBranch, err := t.client.DefaultBranch(ctx)
	if err != nil {
		return fmt.Errorf("cannot determine the default branch: %w", err)
	}
	if branch == defaultBranch {
		return fmt.Errorf("branch %q is the default branch", branch)
	}
	return nil
}

func (t *GitHubOpsTool) mergedPR(ctx context.Context, branch string) (*gh.PullRequest, error) {
	pr, err := t.client.PRView(ctx, branch)
	if err != nil {
		return nil, fmt.Errorf("no pull request for %q: %w", branch, err)
	}
	if pr.HeadRefName != branch {
		return nil, fmt.Errorf("no pull request for %q", branch)
	}
	if !strings.EqualFold(pr.State, "MERGED") {
		return nil, fmt.Errorf("PR #%d for %q is %s, not merged; nothing was deleted", pr.Number, branch, strings.ToLower(pr.State))
	}
	return pr, nil
}

// contained returns the tip of ref when the merged pull request holds every
// commit on it, and "" when the ref does not exist.
func (t *GitHubOpsTool) contained(ctx context.Context, ref string, pr *gh.PullRequest) (string, error) {
	tip, err := t.gitClient.ResolveRef(ctx, ref)
	if err != nil {
		return "", nil // the branch is already gone
	}
	if tip == pr.HeadRefOid {
		return tip, nil
	}
	if base, err := t.gitClient.MergeBase(ctx, tip, pr.HeadRefOid); err == nil && base == tip {
		return tip, nil
	}
	return "", fmt.Errorf("%s has commits that PR #%d did not merge; nothing was deleted", ref, pr.Number)
}

// planCleanup verifies a branch before anything is switched or deleted.
func (t *GitHubOpsTool) planCleanup(ctx context.Context, branch string, local, remote bool) (cleanupPlan, error) {
	var none cleanupPlan
	if err := t.forbidden(ctx, branch); err != nil {
		return none, err
	}
	pr, err := t.mergedPR(ctx, branch)
	if err != nil {
		return none, err
	}
	if err := t.gitClient.FetchPrune(ctx, cleanupRemote); err != nil {
		return none, fmt.Errorf("fetch before cleanup: %w", err)
	}
	plan := cleanupPlan{branch: branch, base: pr.BaseRefName, pr: pr.Number}
	if local {
		if plan.localTip, err = t.contained(ctx, "refs/heads/"+branch, pr); err != nil {
			return none, err
		}
	}
	if remote {
		if plan.remoteTip, err = t.contained(ctx, "refs/remotes/"+cleanupRemote+"/"+branch, pr); err != nil {
			return none, err
		}
	}
	if plan.localTip == "" && plan.remoteTip == "" {
		return none, fmt.Errorf("branch %q is already gone", branch)
	}
	return plan, nil
}

// executeCleanup switches away if needed, then deletes remote and local.
func (t *GitHubOpsTool) executeCleanup(ctx context.Context, plan cleanupPlan) (string, error) {
	var done []string
	current, err := t.gitClient.CurrentBranch(ctx)
	if err != nil {
		return "", err
	}
	if current == plan.branch {
		if err := t.gitClient.Switch(ctx, plan.base); err != nil {
			return "", fmt.Errorf("switch to %s: %w", plan.base, err)
		}
		if err := t.gitClient.PullFFOnly(ctx, cleanupRemote, plan.base); err != nil {
			return "", fmt.Errorf("pull %s: %w", plan.base, err)
		}
		done = append(done, "switched to "+plan.base)
	}
	if plan.remoteTip != "" {
		if err := t.gitClient.DeleteRemoteBranch(ctx, cleanupRemote, plan.branch); err != nil {
			return "", err
		}
		done = append(done, "deleted "+cleanupRemote+"/"+plan.branch)
	}
	if plan.localTip != "" {
		backup, err := t.gitClient.RecordBackup(ctx, "cleanup-"+plan.branch, plan.localTip)
		if err != nil {
			return "", err
		}
		// -D is safe here: GitHub merged these commits and the ref keeps them.
		if err := t.gitClient.BranchDelete(ctx, plan.branch, true); err != nil {
			return "", err
		}
		done = append(done, "deleted local "+plan.branch+" (backup "+backup+")")
	}
	if err := t.gitClient.FetchPrune(ctx, cleanupRemote); err != nil {
		return "", err
	}
	return fmt.Sprintf("PR #%d: %s", plan.pr, strings.Join(done, ", ")), nil
}

func (t *GitHubOpsTool) cleanupTarget(ctx context.Context, in githubOpsArgs) (cleanupPlan, error) {
	branch := strings.TrimSpace(in.Branch)
	if branch == "" {
		current, err := t.gitClient.CurrentBranch(ctx)
		if err != nil || current == "" {
			return cleanupPlan{}, errors.New("not on a branch; pass branch")
		}
		branch = current
	}
	return t.planCleanup(ctx, branch, in.Local == nil || *in.Local, in.Remote == nil || *in.Remote)
}

func (t *GitHubOpsTool) branchCleanup(ctx context.Context, in githubOpsArgs) (Result, error) {
	plan, err := t.cleanupTarget(ctx, in)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	out, err := t.executeCleanup(ctx, plan)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: out}, nil
}

// mergedBranches plans every local branch with a merged pull request. Branches
// without one are skipped; merged ones that fail a check are reported.
func (t *GitHubOpsTool) mergedBranches(ctx context.Context) ([]cleanupPlan, []string, error) {
	branches, err := t.gitClient.LocalBranches(ctx)
	if err != nil {
		return nil, nil, err
	}
	var plans []cleanupPlan
	var failed []string
	for _, branch := range branches {
		if t.forbidden(ctx, branch) != nil {
			continue
		}
		if _, err := t.mergedPR(ctx, branch); err != nil {
			continue
		}
		plan, err := t.planCleanup(ctx, branch, true, true)
		if err != nil {
			failed = append(failed, "failed "+branch+": "+err.Error())
			continue
		}
		plans = append(plans, plan)
	}
	return plans, failed, nil
}

func (t *GitHubOpsTool) branchCleanupAll(ctx context.Context, _ githubOpsArgs) (Result, error) {
	plans, lines, err := t.mergedBranches(ctx)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	for _, plan := range plans {
		out, err := t.executeCleanup(ctx, plan)
		if err != nil {
			lines = append(lines, "failed "+plan.branch+": "+err.Error())
			continue
		}
		lines = append(lines, out)
	}
	if len(lines) == 0 {
		return Result{Content: "no local branch has a merged pull request"}, nil
	}
	return truncated(strings.Join(lines, "\n")), nil
}

// cleanupAfterMerge is pr_merge's delete_branch, through the same checks.
func (t *GitHubOpsTool) cleanupAfterMerge(ctx context.Context, branch string) string {
	result, _ := t.branchCleanup(ctx, githubOpsArgs{Branch: branch})
	if result.Error != "" {
		return "branch not deleted: " + result.Error
	}
	return result.Content
}

// Preview names the pull request and branch tips on the approval card.
func (t *GitHubOpsTool) Preview(ctx context.Context, raw json.RawMessage) (Preview, error) {
	in, err := decodeArgs[githubOpsArgs](raw)
	if err != nil {
		return Preview{}, err
	}
	switch strings.TrimSpace(in.Action) {
	case "branch_cleanup":
		plan, err := t.cleanupTarget(ctx, in)
		if err != nil {
			return Preview{}, err
		}
		return Preview{Notes: []string{plan.describe()}}, nil
	case "branch_cleanup_all":
		plans, notes, err := t.mergedBranches(ctx)
		for _, plan := range plans {
			notes = append(notes, plan.describe())
		}
		return Preview{Notes: notes}, err
	case "pr_merge":
		return t.mergePreview(ctx, in)
	}
	return Preview{}, nil
}

func (t *GitHubOpsTool) mergePreview(ctx context.Context, in githubOpsArgs) (Preview, error) {
	if !in.DeleteBranch || in.Number <= 0 {
		return Preview{}, nil
	}
	pr, err := t.client.PRView(ctx, strconv.Itoa(in.Number))
	if err != nil {
		return Preview{}, err
	}
	return Preview{Notes: []string{fmt.Sprintf("after merging PR #%d: delete branch %s at %s, remote and local (backup ref kept)",
		pr.Number, pr.HeadRefName, shortHash(pr.HeadRefOid))}}, nil
}
