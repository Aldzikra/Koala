// gitops_branch.go lists, creates, switches, renames, and deletes branches.
package tool

import (
	"context"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/pkg/git"
)

func (t *GitOpsTool) branch(ctx context.Context, in gitOpsArgs) (Result, error) {
	sub := strings.TrimSpace(in.Sub)
	if sub == "" {
		sub = "list"
	}
	switch sub {
	case "list":
		return t.branchList(ctx)
	case "create":
		return t.branchCreate(ctx, in)
	case "switch":
		return t.branchSwitch(ctx, in)
	case "rename":
		return t.branchRename(ctx, in)
	case "delete":
		return t.deleteBranch(ctx, in)
	default:
		return Result{Error: fmt.Sprintf("unknown branch sub-action %q", sub)}, nil
	}
}

func (t *GitOpsTool) branchList(ctx context.Context) (Result, error) {
	branches, err := t.gitClient.Branches(ctx)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	var sb strings.Builder
	for _, b := range branches {
		mark := " "
		if b.Current {
			mark = "*"
		}
		upstream := b.Upstream
		if upstream == "" {
			upstream = "no upstream"
		}
		_, _ = fmt.Fprintf(&sb, "%s %s  %s  ahead %d  behind %d\n", mark, b.Name, upstream, b.Ahead, b.Behind)
	}
	return Result{Content: sb.String()}, nil
}

func (t *GitOpsTool) branchCreate(ctx context.Context, in gitOpsArgs) (Result, error) {
	if err := requireName(in.Name, "branch name"); err != nil {
		return Result{Error: err.Error()}, nil
	}
	if err := t.gitClient.BranchCreate(ctx, git.BranchOptions{Name: in.Name, Switch: true}); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: "created and switched to " + in.Name}, nil
}

func (t *GitOpsTool) branchSwitch(ctx context.Context, in gitOpsArgs) (Result, error) {
	if err := requireName(in.Name, "branch name"); err != nil {
		return Result{Error: err.Error()}, nil
	}
	if err := t.gitClient.Switch(ctx, in.Name); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: "switched to " + in.Name}, nil
}

func (t *GitOpsTool) branchRename(ctx context.Context, in gitOpsArgs) (Result, error) {
	if err := requireName(in.Name, "branch name"); err != nil {
		return Result{Error: err.Error()}, nil
	}
	if err := requireName(in.NewName, "new branch name"); err != nil {
		return Result{Error: err.Error()}, nil
	}
	if t.policy.protected(in.Name) || t.policy.protected(in.NewName) {
		return Result{Error: fmt.Sprintf("branch %q is protected and cannot be renamed", in.Name)}, nil
	}
	if err := t.gitClient.BranchRename(ctx, in.Name, in.NewName); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: "renamed " + in.Name + " to " + in.NewName}, nil
}

func (t *GitOpsTool) deleteBranch(ctx context.Context, in gitOpsArgs) (Result, error) {
	if err := requireName(in.Name, "branch name"); err != nil {
		return Result{Error: err.Error()}, nil
	}
	if t.policy.protected(in.Name) {
		return Result{Error: fmt.Sprintf("branch %q is protected and cannot be deleted", in.Name)}, nil
	}
	if !t.policy.AllowDestructive {
		if err := t.gitClient.BranchDelete(ctx, in.Name, false); err != nil {
			return Result{Error: fmt.Sprintf("branch %q is not fully merged; merge it first or enable git.allow_destructive: %v", in.Name, err)}, nil
		}
		return Result{Content: "deleted merged branch " + in.Name}, nil
	}
	if strings.TrimSpace(in.ConfirmText) != in.Name {
		return Result{Error: fmt.Sprintf("confirm_text must exactly match the branch name %q to force-delete it", in.Name)}, nil
	}
	backup, err := t.gitClient.CreateBackup(ctx, "branch-"+in.Name)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if err := t.gitClient.BranchDelete(ctx, in.Name, true); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: fmt.Sprintf("force-deleted branch %s (backup: %s)", in.Name, backup)}, nil
}
