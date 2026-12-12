// undo_revert.go handles pushed commits and the approval card.
package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/aldzikra/koala/internal/editplan"
	"github.com/aldzikra/koala/internal/journal"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/gitsec"
)

// revert adds a commit that reverses a pushed one. The new commit is journalled
// like any other, so it can itself be undone.
func (u *UndoTool) revert(ctx context.Context, entry journal.Entry, sha string) (string, error) {
	paths, err := u.repo.client.CommitPaths(ctx, sha)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(paths, func(p string) bool {
		return gitsec.IsSensitive(p, nil) && !gitsec.Allowed(p, u.allow)
	}) {
		return "", errors.New("blocked by the security guard: the commit touches a secret file")
	}
	scope := journalScope{action: "revert", refs: true}
	before, err := u.repo.snapshot(ctx, scope, nil)
	if err != nil {
		return "", err
	}
	if err := u.repo.client.Revert(ctx, sha); err != nil {
		return "", err
	}
	after, err := u.repo.snapshot(ctx, scope, nil)
	if err != nil {
		return "", err
	}
	change, _ := u.repo.diff(ctx, scope, before, after)
	id, err := u.journal.Record(ctx, journal.Entry{
		RepoRoot: u.repo.root, Tool: u.name, Action: "revert", Kind: journal.KindAction,
		Summary: fmt.Sprintf("reverted %s with %s", shortSHA(sha), shortSHA(after.head)), Data: change,
	}, nil)
	if err != nil {
		return "", err
	}
	out := fmt.Sprintf("created revert commit %s for %s; push it to update the remote", shortSHA(after.head), shortSHA(sha))
	return out, u.journal.MarkUndone(ctx, entry.ID, id)
}

// Preview shows what an undo or redo restores, with a diff for files.
func (u *UndoTool) Preview(ctx context.Context, raw json.RawMessage) (Preview, error) {
	in, err := decodeArgs[undoArgs](raw)
	if err != nil {
		return Preview{}, err
	}
	call := *u
	var entry journal.Entry
	var change journal.Change
	switch strings.TrimSpace(in.Action) {
	case "undo":
		if entry, err = call.find(ctx, in); err != nil {
			return Preview{}, err
		}
		change, err = entry.Data.Invert(), call.ordered(ctx, entry.ID, entry.Data)
	case "redo":
		var undo journal.Entry
		if undo, entry, err = call.latestUndo(ctx); err != nil {
			return Preview{}, err
		}
		change, err = entry.Data, call.ordered(ctx, undo.ID, entry.Data)
	default:
		return Preview{}, nil
	}
	if err != nil {
		return Preview{}, err
	}
	call.entry = entry.ID
	preview := Preview{Notes: []string{fmt.Sprintf("%s #%d %s: %s", in.Action, entry.ID, entry.Tool, entry.Summary)}}
	preview.Notes = append(preview.Notes, restoreNotes(change)...)
	preview.Patch = call.filePatch(change)
	err = call.check(ctx, change, true)
	var pushed pushedError
	if errors.As(err, &pushed) && in.Revert {
		preview.Notes = append(preview.Notes, "pushed: creates a revert commit for "+shortSHA(pushed.sha))
		err = nil
	}
	return preview, err
}

// restoreNotes lists the non-file effects of applying a change.
func restoreNotes(c journal.Change) []string {
	var notes []string
	if c.Head != nil {
		notes = append(notes, "switch to "+c.Head.After)
	}
	for _, ref := range c.Refs {
		switch {
		case ref.After == "":
			notes = append(notes, "delete branch "+ref.Name)
		case ref.Before == "":
			notes = append(notes, "restore branch "+ref.Name+" at "+shortSHA(ref.After))
		default:
			notes = append(notes, "move "+ref.Name+" "+shortSHA(ref.Before)+" → "+shortSHA(ref.After)+" (index and files kept)")
		}
	}
	for _, p := range c.Index {
		notes = append(notes, "restore the staged state of "+p.Path)
	}
	if c.Stash != nil {
		verb := map[string]string{
			journal.StashPush: "stash the changes again", journal.StashUnpush: "pop the stash back",
			journal.StashRemove: "drop the stash", journal.StashStore: "put the stash back on the list (files are not touched)",
		}
		notes = append(notes, verb[c.Stash.Op]+" "+shortSHA(c.Stash.SHA))
	}
	return notes
}

func (u *UndoTool) filePatch(c journal.Change) string {
	var patch strings.Builder
	for _, f := range c.Files {
		after := ""
		if f.AfterBlob != "" {
			body, err := u.journal.Blob(u.repo.root, u.entry, f.AfterBlob)
			if err != nil {
				continue
			}
			after = string(body)
		}
		patch.WriteString(editplan.Unified(f.Path, string(u.repo.readFile(f.Path).body), after))
	}
	return git.MaskSecrets(patch.String())
}

func stashRef(i int) string { return fmt.Sprintf("stash@{%d}", i) }
