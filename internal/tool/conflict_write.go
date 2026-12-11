// conflict_write.go writes resolutions, as one transaction, and stages the
// files that are fully resolved.
package tool

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/aldzikra/koala/internal/conflict"
	"github.com/aldzikra/koala/pkg/git"
)

type fileWrite struct {
	file    conflictFile
	result  string
	resolve bool // fully resolved, so it can be staged
}

// newSecret finds a credential in a line that neither side had.
func newSecret(w fileWrite) bool {
	known := map[string]bool{}
	for _, body := range []string{w.file.content, w.file.stages.Ours, w.file.stages.Theirs} {
		for _, line := range strings.Split(body, "\n") {
			known[strings.TrimSuffix(line, "\r")] = true
		}
	}
	return slices.ContainsFunc(strings.Split(w.result, "\n"), func(line string) bool {
		_, secret := git.FindSecret(line)
		return secret && !known[strings.TrimSuffix(line, "\r")]
	})
}

// write puts every file or none, then stages the resolved ones.
func (t *ConflictResolveTool) write(ctx context.Context, writes []fileWrite) (string, error) {
	txn := &preparedTransaction{snapshot: &changeSnapshot{before: map[string]*string{}}}
	var staged []string
	for _, w := range writes {
		if newSecret(w) {
			return "", fmt.Errorf("blocked by the security guard: the resolution of %s adds a secret", w.file.Path)
		}
		// Never stage a file that still holds a marker.
		if w.resolve && conflict.HasMarkers(w.result) {
			return "", fmt.Errorf("%s still holds conflict markers", w.file.Path)
		}
		path, err := t.runner.writePath(w.file.Path)
		if err != nil {
			return "", err
		}
		before := w.file.content
		txn.snapshot.before[path] = &before
		txn.changes = append(txn.changes, preparedChange{spec: Change{Path: path}, op: "edit", final: w.result})
		if w.resolve {
			staged = append(staged, path)
		}
	}
	if err := t.runner.execute(ctx, txn); err != nil {
		return "", err
	}
	if len(staged) > 0 {
		if err := t.client.Add(ctx, staged); err != nil {
			return "", errors.Join(err, rollbackSnapshot(ctx, t.runner.repoSvc, t.client, t.root, txn.snapshot))
		}
	}
	return fmt.Sprintf("wrote %d files, staged %d: %s", len(writes), len(staged), strings.Join(staged, ", ")), nil
}

// claim turns the proposals of a call into writes, if the user and the files
// still agree with them.
func (t *ConflictResolveTool) claim(ctx context.Context, ids []string) ([]fileWrite, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	proposals, err := t.selected(ids)
	if err != nil {
		return nil, err
	}
	var writes []fileWrite
	for i, p := range proposals {
		if p.skipped {
			delete(t.proposals, ids[i])
			return nil, fmt.Errorf("not written: the user skipped %s. Leave it in conflict and go on", p.file.Path)
		}
		if feedback := p.feedback; feedback != "" {
			p.feedback = ""
			return nil, fmt.Errorf("not written. The user wants changes to %s: %s\nPropose again, then apply", p.file.Path, feedback)
		}
		current, err := t.load(ctx, p.file.Path)
		if err != nil {
			return nil, err
		}
		if current.content != p.file.content {
			return nil, fmt.Errorf("%s changed since the proposal; propose again", p.file.Path)
		}
		writes = append(writes, fileWrite{file: p.file, result: p.result, resolve: true})
	}
	return writes, nil
}

func (t *ConflictResolveTool) apply(ctx context.Context, in conflictArgs) (string, error) {
	writes, err := t.claim(ctx, in.ProposalIDs)
	if err != nil {
		return "", err
	}
	out, err := t.write(ctx, writes)
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, id := range in.ProposalIDs {
		delete(t.proposals, id)
	}
	return out, nil
}

// autoWrites resolves the certain blocks of every conflicted file.
func (t *ConflictResolveTool) autoWrites(ctx context.Context) ([]fileWrite, string, error) {
	files, err := t.client.ConflictFiles(ctx)
	if err != nil {
		return nil, "", err
	}
	var writes []fileWrite
	var report strings.Builder
	for _, path := range files {
		f, err := t.mergeable(ctx, path)
		if err != nil {
			continue
		}
		var res []conflict.Resolution
		for _, block := range f.Blocks {
			if r, ok := conflict.AutoResolvable(block); ok {
				res = append(res, r)
				fmt.Fprintf(&report, "\n## %s block %d · %s\nwhy: %s\n", path, r.BlockIndex, r.Strategy, r.Rationale)
				lines, _ := block.Lines(r)
				writeSide(&report, "result", lines)
			}
		}
		if len(res) == 0 {
			continue
		}
		result, err := conflict.ApplyPartial(f.FileConflict, f.content, res)
		if err != nil {
			return nil, "", err
		}
		writes = append(writes, fileWrite{file: f, result: result, resolve: len(res) == len(f.Blocks)})
	}
	if len(writes) == 0 {
		return nil, "", errors.New("no block is safe to resolve automatically")
	}
	return writes, git.MaskSecrets(report.String()), nil
}

func (t *ConflictResolveTool) auto(ctx context.Context, _ conflictArgs) (string, error) {
	writes, _, err := t.autoWrites(ctx)
	if err != nil {
		return "", err
	}
	return t.write(ctx, writes)
}

func (t *ConflictResolveTool) choose(ctx context.Context, in conflictArgs) (string, error) {
	if err := t.client.ChooseSide(ctx, in.Path, in.Side); err != nil {
		return "", err
	}
	return fmt.Sprintf("resolved %s with %s and staged it", in.Path, in.Side), nil
}
