// gitops_reset.go implements the safe reset action: it plans the move, backs
// up the old tip and, for hard resets, the discarded index and files.
package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/aldzikra/koala/internal/journal"
	"github.com/aldzikra/koala/pkg/git"
)

// resetPlan is what a reset would do, computed before anything changes.
type resetPlan struct {
	mode, target, branch, head, targetHash string
	paths                                  []string
	commits                                []git.LogEntry
	pushed                                 []string
	files                                  []git.FileState
	moves                                  bool
	warnings                               []string
}

// planReset gathers every fact the safety rules and the card need. It performs
// no writes.
func (t *GitOpsTool) planReset(ctx context.Context, in gitOpsArgs) (resetPlan, error) {
	paths := cleanPaths(in.Paths)
	if len(paths) > 0 {
		return t.planPathReset(ctx, in, paths)
	}
	plan, err := t.buildResetPlan(ctx, in)
	if err != nil {
		return resetPlan{}, err
	}
	if err := t.checkResetTarget(ctx, plan); err != nil {
		return resetPlan{}, err
	}
	if err := t.checkResetPushed(&plan, in.ConfirmText); err != nil {
		return resetPlan{}, err
	}
	return plan, nil
}

// buildResetPlan validates the mode and target and collects the facts the
// safety checks need.
func (t *GitOpsTool) buildResetPlan(ctx context.Context, in gitOpsArgs) (resetPlan, error) {
	mode, err := resetMode(in.Mode)
	if err != nil {
		return resetPlan{}, err
	}
	if err := t.refuseActiveOperation(ctx); err != nil {
		return resetPlan{}, err
	}
	target := strings.TrimSpace(in.Target)
	if target == "" {
		target = "HEAD"
	}
	branch, err := t.gitClient.CurrentBranch(ctx)
	if err != nil {
		return resetPlan{}, err
	}
	head, err := t.gitClient.ResolveRef(ctx, "HEAD")
	if err != nil {
		return resetPlan{}, err
	}
	targetHash, err := t.gitClient.ResolveRef(ctx, target)
	if err != nil {
		return resetPlan{}, fmt.Errorf("target %q: %w", target, err)
	}
	plan := resetPlan{
		mode: mode, target: target, branch: branch, head: head, targetHash: targetHash,
		moves: head != targetHash,
	}
	if plan.moves {
		if plan.commits, plan.pushed, err = t.droppedCommits(ctx, head, targetHash); err != nil {
			return resetPlan{}, err
		}
	}
	if mode == "hard" {
		if plan.files, err = t.changedFiles(ctx); err != nil {
			return resetPlan{}, err
		}
	}
	return plan, nil
}

// droppedCommits lists what a move would drop and which of those are already
// published.
func (t *GitOpsTool) droppedCommits(ctx context.Context, head, target string) ([]git.LogEntry, []string, error) {
	commits, err := t.gitClient.LogRange(ctx, target+".."+head, 200)
	if err != nil {
		return nil, nil, err
	}
	var pushed []string
	for _, commit := range commits {
		onRemote, err := t.gitClient.Pushed(ctx, commit.Hash)
		if err != nil {
			return nil, nil, err
		}
		if onRemote {
			pushed = append(pushed, commit.Hash)
		}
	}
	return commits, pushed, nil
}

func (t *GitOpsTool) planPathReset(ctx context.Context, in gitOpsArgs, paths []string) (resetPlan, error) {
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode != "" && mode != "mixed" {
		return resetPlan{}, fmt.Errorf("a path reset only changes the index; mode must be mixed or omitted")
	}
	target := strings.TrimSpace(in.Target)
	if target != "" && target != "HEAD" {
		return resetPlan{}, fmt.Errorf("a path reset cannot move HEAD")
	}
	if err := t.refuseActiveOperation(ctx); err != nil {
		return resetPlan{}, err
	}
	head, err := t.gitClient.ResolveRef(ctx, "HEAD")
	if err != nil {
		return resetPlan{}, err
	}
	return resetPlan{mode: "mixed", target: "HEAD", head: head, paths: paths}, nil
}

// refuseActiveOperation keeps reset out of a half-finished merge or rebase.
func (t *GitOpsTool) refuseActiveOperation(ctx context.Context) error {
	op, err := t.gitClient.OperationState(ctx)
	if err != nil {
		return err
	}
	switch op.Kind {
	case git.OpNone:
		return nil
	case git.OpMerge, git.OpRebase:
		return fmt.Errorf("a %s is in progress; run conflict_resolve abort first", op.Kind)
	default:
		return fmt.Errorf("a %s is in progress; finish it or abort it first", op.Kind)
	}
}

// changedFiles lists tracked paths a hard reset would overwrite.
func (t *GitOpsTool) changedFiles(ctx context.Context) ([]git.FileState, error) {
	snap, err := t.gitClient.StatusSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	var files []git.FileState
	for _, file := range snap.Files {
		if file.Index == "?" && file.Work == "?" {
			continue // hard reset keeps untracked files
		}
		files = append(files, file)
	}
	return files, nil
}

// checkResetTarget covers keep ancestry and the protected-branch rule.
func (t *GitOpsTool) checkResetTarget(ctx context.Context, plan resetPlan) error {
	if plan.mode == "keep" && plan.moves {
		ancestor, err := t.gitClient.IsAncestor(ctx, plan.targetHash, plan.head)
		if err != nil {
			return err
		}
		if !ancestor {
			return fmt.Errorf("%s is not an ancestor of HEAD; keep only moves backwards", plan.target)
		}
	}
	if len(plan.pushed) > 0 && t.policy.protected(plan.branch) {
		return fmt.Errorf("branch %q is protected and this reset would move it behind commits already on the remote", plan.branch)
	}
	return nil
}

// checkResetPushed enforces the destructive and confirm_text rules.
func (t *GitOpsTool) checkResetPushed(plan *resetPlan, confirm string) error {
	confirm = strings.TrimSpace(confirm)
	if plan.mode == "hard" {
		if !t.policy.AllowDestructive {
			return fmt.Errorf("hard reset requires git.allow_destructive: true")
		}
		if plan.branch == "" {
			return fmt.Errorf("hard reset needs a checked-out branch to confirm")
		}
		if confirm != plan.branch {
			return fmt.Errorf("hard reset requires confirm_text to exactly match the branch name %q", plan.branch)
		}
	}
	if len(plan.pushed) == 0 {
		return nil
	}
	hashes := make([]string, len(plan.pushed))
	for i, sha := range plan.pushed {
		hashes[i] = shortHash(sha)
	}
	if plan.mode == "soft" || plan.mode == "mixed" {
		if confirm == plan.branch {
			plan.warnings = append(plan.warnings,
				"! dropped commits are already pushed; restoring them needs a force push, which Koala does not support. Use git revert for shared history")
			return nil
		}
		return fmt.Errorf("commits %s are already pushed; a soft or mixed reset would need a force push. Confirm with confirm_text = %q, or use git revert",
			strings.Join(hashes, ", "), plan.branch)
	}
	return fmt.Errorf("commits %s are already pushed; refusing to %s them. Use git revert instead",
		strings.Join(hashes, ", "), plan.mode)
}

// reset is the git_ops action.
func (t *GitOpsTool) reset(ctx context.Context, in gitOpsArgs) (Result, error) {
	plan, err := t.planReset(ctx, in)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	beforeIndex, _, err := t.gitClient.IndexEntries(ctx)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	headBackup, worktreeBackup, err := t.backupReset(ctx, plan)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if err := t.gitClient.Reset(ctx, plan.mode, plan.target, plan.paths); err != nil {
		return Result{Error: err.Error()}, nil
	}
	id, journalErr := t.recordReset(ctx, plan, beforeIndex, headBackup, worktreeBackup)
	content := resetContent(plan, headBackup, worktreeBackup, id)
	if journalErr != nil {
		content += "\nundo journal: not recorded: " + journalErr.Error()
	}
	return truncated(content), nil
}

// backupReset records the old HEAD and, for hard, the index and files.
func (t *GitOpsTool) backupReset(ctx context.Context, plan resetPlan) (string, string, error) {
	var headBackup, worktreeBackup string
	var err error
	if plan.moves {
		headBackup, err = t.gitClient.RecordBackup(ctx, "reset", plan.head)
		if err != nil {
			return "", "", err
		}
	}
	if plan.mode == "hard" {
		stash, stashErr := t.gitClient.StashCreate(ctx)
		if stashErr != nil {
			return "", "", stashErr
		}
		if stash != "" {
			worktreeBackup, err = t.gitClient.RecordBackup(ctx, "reset-worktree", stash)
			if err != nil {
				return "", "", err
			}
		}
	}
	return headBackup, worktreeBackup, nil
}

// recordReset writes the undo entry by hand, because the generic snapshot
// cannot describe the backups.
func (t *GitOpsTool) recordReset(ctx context.Context, plan resetPlan, beforeIndex map[string]string, headBackup, worktreeBackup string) (int64, error) {
	if t.journal == nil {
		return 0, nil
	}
	change := journal.Change{Undoable: true}
	if len(plan.paths) == 0 && (plan.mode == "hard" || plan.moves) {
		change.Reset = &journal.Reset{
			Mode: plan.mode, Branch: plan.branch, Before: plan.head, After: plan.targetHash,
			Backup: headBackup, Worktree: worktreeBackup,
		}
	}
	if plan.mode == "mixed" {
		afterIndex, _, err := t.gitClient.IndexEntries(ctx)
		if err != nil {
			return 0, err
		}
		change.Index = indexChanges(beforeIndex, afterIndex)
		if !plan.moves {
			change.IndexHead = plan.head
		}
	}
	if change.Empty() {
		return 0, nil
	}
	return t.journal.Record(ctx, journal.Entry{
		RepoRoot: t.gitClient.Root(), Tool: "git_ops", Action: "reset",
		Kind: journal.KindAction, Summary: plan.summary(), Data: change,
	}, nil)
}

func indexChanges(before, after map[string]string) []journal.IndexPath {
	names := make([]string, 0, len(before)+len(after))
	for name := range before {
		names = append(names, name)
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	var changes []journal.IndexPath
	for _, name := range names {
		if before[name] == after[name] {
			continue
		}
		changes = append(changes, journal.IndexPath{Path: name, Before: before[name], After: after[name]})
	}
	return changes
}

func resetContent(plan resetPlan, headBackup, worktreeBackup string, id int64) string {
	var sb strings.Builder
	sb.WriteString(plan.summary())
	if len(plan.paths) == 0 {
		_, _ = fmt.Fprintf(&sb, "\nbranch %s now at %s", plan.branch, shortHash(plan.targetHash))
	}
	if headBackup != "" {
		sb.WriteString("\nbackup: " + headBackup)
	}
	if worktreeBackup != "" {
		sb.WriteString("\nworktree backup: " + worktreeBackup)
	}
	if id > 0 {
		_, _ = fmt.Fprintf(&sb, "\nundo: /undo (#%d)", id)
	}
	for _, warning := range plan.warnings {
		sb.WriteString("\n" + warning)
	}
	return sb.String()
}

// Preview describes the reset on the approval card before it runs.
func (t *GitOpsTool) Preview(ctx context.Context, raw json.RawMessage) (Preview, error) {
	in := decodeArgsLenient[gitOpsArgs](raw)
	plan, err := t.planReset(ctx, in)
	if err != nil {
		return Preview{}, err
	}
	notes := []string{plan.summary()}
	if len(plan.paths) > 0 {
		notes = append(notes, "paths: "+pathsSummary(plan.paths), "the working tree is untouched")
		return Preview{Notes: notes}, nil
	}
	const shownCommits = 8
	for i, commit := range plan.commits {
		if i == shownCommits {
			notes = append(notes, fmt.Sprintf("… +%d more", len(plan.commits)-shownCommits))
			break
		}
		notes = append(notes, fmt.Sprintf("drops %s %s", shortHash(commit.Hash), commit.Message))
	}
	if len(plan.pushed) > 0 {
		notes = append(notes, "! some dropped commits are already on the remote")
	}
	if plan.mode == "hard" {
		const shownFiles = 6
		for i, file := range plan.files {
			if i == shownFiles {
				notes = append(notes, fmt.Sprintf("… +%d more changed files", len(plan.files)-shownFiles))
				break
			}
			notes = append(notes, "discards "+file.Path)
		}
		if len(plan.files) == 0 {
			notes = append(notes, "no uncommitted changes to discard")
		}
	}
	notes = append(notes, plan.warnings...)
	restore := "restore: /undo"
	if plan.moves || plan.mode == "hard" {
		restore += ", or a refs/koala/backup/<timestamp>-reset ref"
	}
	notes = append(notes, restore)
	return Preview{Notes: notes}, nil
}
