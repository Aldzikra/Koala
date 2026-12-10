// gitops_stash.go lists, shows, pushes, applies, and drops stash entries.
package tool

import (
	"context"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/pkg/git"
)

func (t *GitOpsTool) stash(ctx context.Context, in gitOpsArgs) (Result, error) {
	sub := strings.TrimSpace(in.Sub)
	if sub == "" {
		sub = "list"
	}
	ref := strings.TrimSpace(in.Ref)
	if ref == "" {
		ref = "stash@{0}"
	}
	switch sub {
	case "list":
		return t.stashList(ctx)
	case "show":
		return t.stashShow(ctx, ref)
	case "push":
		return t.stashPush(ctx, in)
	case "apply", "pop":
		return t.stashApply(ctx, ref, sub == "pop")
	case "drop":
		return t.stashDrop(ctx, ref)
	default:
		return Result{Error: fmt.Sprintf("unknown stash sub-action %q", sub)}, nil
	}
}

func (t *GitOpsTool) stashList(ctx context.Context) (Result, error) {
	entries, err := t.gitClient.StashList(ctx)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if len(entries) == 0 {
		return Result{Content: "no stashes"}, nil
	}
	var sb strings.Builder
	for _, entry := range entries {
		_, _ = fmt.Fprintf(&sb, "%s %s\n", entry.Ref, entry.Message)
	}
	return Result{Content: sb.String()}, nil
}

func (t *GitOpsTool) stashShow(ctx context.Context, ref string) (Result, error) {
	patch, err := t.gitClient.StashShow(ctx, ref)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return truncated(git.MaskSecrets(patch)), nil
}

func (t *GitOpsTool) stashPush(ctx context.Context, in gitOpsArgs) (Result, error) {
	message := strings.TrimSpace(in.Name)
	if message == "" {
		message = strings.TrimSpace(in.Message)
	}
	if err := t.gitClient.Stash(ctx, git.StashOptions{Action: "push", Message: message}); err != nil {
		return Result{Error: err.Error()}, nil
	}
	if message == "" {
		return Result{Content: "stashed changes"}, nil
	}
	return Result{Content: "stashed changes: " + message}, nil
}

func (t *GitOpsTool) stashApply(ctx context.Context, ref string, pop bool) (Result, error) {
	if err := t.gitClient.StashApply(ctx, ref, pop); err != nil {
		return Result{Error: err.Error()}, nil
	}
	action := "applied"
	if pop {
		action = "popped"
	}
	return Result{Content: action + " " + ref}, nil
}

func (t *GitOpsTool) stashDrop(ctx context.Context, ref string) (Result, error) {
	sha, err := t.gitClient.ResolveRef(ctx, ref)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	backup, err := t.gitClient.RecordBackup(ctx, "stash-"+ref, sha)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if err := t.gitClient.StashDrop(ctx, ref); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: fmt.Sprintf("dropped %s (backup: %s)", ref, backup)}, nil
}
