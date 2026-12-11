// conflict_sequence.go continues or aborts the operation, and previews every
// action that asks first.
package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/conflict"
	"github.com/aldzikra/koala/pkg/git"
)

func (t *ConflictResolveTool) operation(ctx context.Context) (git.Operation, error) {
	op, err := t.client.OperationState(ctx)
	if err == nil && op.Kind == git.OpNone {
		err = errors.New("no merge, rebase, cherry-pick or revert is in progress")
	}
	return op, err
}

// verifyStaged refuses to commit a file that still holds markers.
func (t *ConflictResolveTool) verifyStaged(ctx context.Context) error {
	snapshot, err := t.client.StatusSnapshot(ctx)
	if err != nil {
		return err
	}
	for _, file := range snapshot.Files {
		content, err := t.client.StagedBlob(ctx, file.Path)
		if err == nil && !strings.ContainsRune(content, 0) && conflict.HasMarkers(content) {
			return fmt.Errorf("%s is staged with conflict markers; fix it before continuing", file.Path)
		}
	}
	return nil
}

// verify runs the configured checks and reports what ran.
func (t *ConflictResolveTool) verify(ctx context.Context) (string, error) {
	selected, err := t.checks.selectChecks("all")
	if err != nil || len(selected) == 0 {
		return "no checks are configured\n", err
	}
	out := t.checks.runSelected(ctx, selected)
	if strings.Contains(out, "FAIL ") || strings.Contains(out, "CANCELLED ") {
		return "", fmt.Errorf("checks failed, so nothing was continued:\n%s", out)
	}
	return out, nil
}

func (t *ConflictResolveTool) proceed(ctx context.Context, _ conflictArgs) (string, error) {
	op, err := t.operation(ctx)
	if err != nil {
		return "", err
	}
	files, err := t.client.ConflictFiles(ctx)
	if err != nil {
		return "", err
	}
	if len(files) > 0 {
		return "", fmt.Errorf("still in conflict: %s", strings.Join(files, ", "))
	}
	if err := t.verifyStaged(ctx); err != nil {
		return "", err
	}
	checks, err := t.verify(ctx)
	if err != nil {
		return "", err
	}
	output, runErr := t.client.Sequence(ctx, op.Kind, false)
	return t.afterContinue(ctx, op.Kind, checks, output, runErr)
}

// afterContinue reports a finished operation, or the next step of a rebase
// that stopped again.
func (t *ConflictResolveTool) afterContinue(ctx context.Context, kind git.OperationKind, checks, output string, runErr error) (string, error) {
	next, err := t.client.OperationState(ctx)
	if err != nil {
		return "", err
	}
	if next.Kind == git.OpNone && runErr == nil {
		return fmt.Sprintf("%s%s completed\n%s", checks, kind, output), nil
	}
	files, err := t.client.ConflictFiles(ctx)
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", errors.Join(fmt.Errorf("%s did not finish: %s", kind, output), runErr)
	}
	return fmt.Sprintf("%s%s\n! %d files in conflict at this step: %s\nResolve them, then continue again.",
		checks, operationLine(next), len(files), strings.Join(files, ", ")), nil
}

func (t *ConflictResolveTool) abort(ctx context.Context, _ conflictArgs) (string, error) {
	op, err := t.operation(ctx)
	if err != nil {
		return "", err
	}
	backup, err := t.client.BackupWorktree(ctx, "abort-"+string(op.Kind))
	if err != nil {
		return "", fmt.Errorf("nothing was aborted, the backup failed: %w", err)
	}
	if _, err := t.client.Sequence(ctx, op.Kind, true); err != nil {
		return "", err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	clear(t.proposals)
	return fmt.Sprintf("%s aborted; the files as they were are in %s", op.Kind, backup), nil
}

// Preview builds the approval card of the actions that ask.
func (t *ConflictResolveTool) Preview(ctx context.Context, raw json.RawMessage) (Preview, error) {
	in := decodeArgsLenient[conflictArgs](raw)
	switch strings.TrimSpace(in.Action) {
	case "apply":
		return t.previewApply(in.ProposalIDs)
	case "auto":
		_, report, err := t.autoWrites(ctx)
		return Preview{Report: report}, err
	case "choose":
		return Preview{Notes: []string{fmt.Sprintf("%s: keep %s, dropping the other version of the whole file", in.Path, in.Side)}}, nil
	}
	op, err := t.operation(ctx)
	if err != nil {
		return Preview{}, err
	}
	notes := []string{operationLine(op)}
	if strings.TrimSpace(in.Action) == "abort" {
		notes = append(notes, "! abort discards the resolutions made so far (a backup ref is kept)")
	} else if selected, err := t.checks.selectChecks("all"); err == nil {
		for _, check := range selected {
			notes = append(notes, "runs first: "+check.command)
		}
	}
	return Preview{Notes: notes}, nil
}

func (t *ConflictResolveTool) previewApply(ids []string) (Preview, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	proposals, err := t.selected(ids)
	if err != nil {
		return Preview{}, err
	}
	var b strings.Builder
	for _, p := range proposals {
		fmt.Fprintf(&b, "== %s%s", p.file.Path, p.report())
	}
	return Preview{Report: b.String()}, nil
}
