// undo_check.go verifies, before anything is changed, that the repository is
// still in the state the change starts from.
package tool

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/aldzikra/koala/internal/journal"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/gitsec"
)

// pushedError means a commit already left this machine.
type pushedError struct{ sha string }

func (e pushedError) Error() string {
	return "commit " + shortSHA(e.sha) + " is already pushed, so it cannot be undone"
}

var errNoForce = errors.New("nothing was changed")

func changed(format string, args ...any) error {
	return fmt.Errorf("refused: "+format+"; %w", append(args, errNoForce)...)
}

func (u *UndoTool) check(ctx context.Context, c journal.Change, undo bool) error {
	checks := []func(context.Context, journal.Change) error{
		u.checkRefs, u.checkIndex, u.checkFiles, u.checkStash, u.checkSecrets,
	}
	for _, check := range checks {
		if err := check(ctx, c); err != nil {
			return err
		}
	}
	return u.checkReset(ctx, c, undo)
}

func (u *UndoTool) checkRefs(ctx context.Context, c journal.Change) error {
	if len(c.Refs) == 0 && c.Head == nil {
		return nil
	}
	tips, err := u.repo.client.BranchTips(ctx)
	if err != nil {
		return err
	}
	current, err := u.repo.client.CurrentBranch(ctx)
	if err != nil {
		return err
	}
	if c.Head != nil && current != c.Head.Before {
		return changed("HEAD moved to %q, expected %q", current, c.Head.Before)
	}
	for _, ref := range c.Refs {
		if tips[ref.Name] != ref.Before {
			return changed("branch %s is now %s, expected %s", ref.Name, refState(tips[ref.Name]), refState(ref.Before))
		}
		if err := u.checkMove(ctx, c, ref, current); err != nil {
			return err
		}
	}
	return nil
}

// checkMove guards a branch that moves between two commits, or disappears.
func (u *UndoTool) checkMove(ctx context.Context, c journal.Change, ref journal.Ref, current string) error {
	if ref.After == "" && ref.Name == current && c.Head == nil {
		// Only undoing the first commit may remove the checked out branch.
		if len(c.Committed) == 0 {
			return changed("branch %s is checked out", ref.Name)
		}
		return u.checkPushed(ctx, ref.Before)
	}
	if ref.Before == "" || ref.After == "" {
		return nil
	}
	if ref.Name != current {
		return changed("HEAD moved to %q; switch to %s first", current, ref.Name)
	}
	forward, err := u.repo.client.IsAncestor(ctx, ref.Before, ref.After)
	if err != nil || forward {
		return err
	}
	return u.checkPushed(ctx, ref.Before)
}

func (u *UndoTool) checkPushed(ctx context.Context, sha string) error {
	pushed, err := u.repo.client.Pushed(ctx, sha)
	if err == nil && pushed {
		return pushedError{sha: sha}
	}
	return err
}

func refState(sha string) string {
	if sha == "" {
		return "missing"
	}
	return "at " + shortSHA(sha)
}

// checkReset verifies the branch is still where the reset left it and that a
// hard reset's worktree backup can be applied cleanly.
func (u *UndoTool) checkReset(ctx context.Context, c journal.Change, undo bool) error {
	r := c.Reset
	if r == nil {
		return nil
	}
	if r.After == "" {
		return changed("the reset entry has no target commit")
	}
	head, err := u.repo.client.ResolveRef(ctx, "HEAD")
	if err != nil {
		return err
	}
	if r.Before != "" && head != r.Before {
		return changed("HEAD moved from %s to %s since the reset", shortSHA(r.Before), shortSHA(head))
	}
	if r.Branch != "" {
		branch, err := u.repo.client.CurrentBranch(ctx)
		if err != nil {
			return err
		}
		if branch != r.Branch {
			return changed("HEAD is on %q, expected %q", branch, r.Branch)
		}
	}
	if _, err := u.repo.client.ResolveRef(ctx, r.After); err != nil {
		return changed("the target commit %s is gone", shortSHA(r.After))
	}
	return u.checkWorktree(ctx, r, undo)
}

// checkWorktree makes sure a hard reset undo can overwrite the files without
// losing newer edits. Untracked files are left alone. Redo discards the restored
// files on purpose, so it needs no clean tree.
func (u *UndoTool) checkWorktree(ctx context.Context, r *journal.Reset, undo bool) error {
	if r.Worktree == "" || !undo {
		return nil
	}
	if _, err := u.repo.client.ResolveRef(ctx, r.Worktree); err != nil {
		return changed("the worktree backup %s is gone", r.Worktree)
	}
	out, err := u.repo.client.Status(ctx)
	if err != nil {
		return err
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "??") {
			return changed("the working tree has newer changes; commit or stash them first")
		}
	}
	return nil
}

func (u *UndoTool) checkIndex(ctx context.Context, c journal.Change) error {
	if len(c.Index) == 0 {
		return nil
	}
	if head, _ := u.repo.client.ResolveRef(ctx, "HEAD"); c.IndexHead != "" && len(c.Refs) == 0 && head != c.IndexHead {
		return changed("HEAD moved from %s to %s", shortSHA(c.IndexHead), shortSHA(head))
	}
	entries, _, err := u.repo.client.IndexEntries(ctx)
	if err != nil {
		return err
	}
	for _, p := range c.Index {
		if entries[p.Path] != p.Before {
			return changed("the staged state of %s changed since", p.Path)
		}
	}
	return nil
}

func (u *UndoTool) checkFiles(ctx context.Context, c journal.Change) error {
	if !u.ofConflict {
		paths := make([]string, len(c.Files))
		for i, f := range c.Files {
			paths[i] = f.Path
		}
		if err := u.repo.refuseConflicted(ctx, paths, nil); err != nil {
			return err
		}
	}
	for _, f := range c.Files {
		if u.repo.readFile(f.Path).sha != f.BeforeSHA {
			return changed("%s was modified since", f.Path)
		}
	}
	return nil
}

func (u *UndoTool) checkStash(ctx context.Context, c journal.Change) error {
	if c.Stash == nil || c.Stash.Op == journal.StashPush {
		return nil
	}
	stashes, err := u.repo.client.Stashes(ctx)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(stashes, func(s git.LogEntry) bool { return s.Hash == c.Stash.SHA })
	switch {
	case c.Stash.Op == journal.StashUnpush && at != 0:
		return changed("the stash %s is no longer on top", shortSHA(c.Stash.SHA))
	case c.Stash.Op == journal.StashRemove && at < 0:
		return changed("the stash %s is gone", shortSHA(c.Stash.SHA))
	case c.Stash.Op == journal.StashStore && at >= 0:
		return changed("the stash %s is already listed", shortSHA(c.Stash.SHA))
	}
	return nil
}

// checkSecrets keeps an undo from putting a secret back where git would
// publish it, unless security.allow_paths covers the file.
func (u *UndoTool) checkSecrets(ctx context.Context, c journal.Change) error {
	var exposed []string
	for _, p := range c.Index {
		if p.Before == "" && p.After != "" && gitsec.IsSensitive(p.Path, nil) {
			exposed = append(exposed, p.Path)
		}
	}
	for _, f := range c.Files {
		if f.AfterSHA != "" && u.exposes(ctx, f) {
			exposed = append(exposed, f.Path)
		}
	}
	exposed = slices.DeleteFunc(exposed, func(p string) bool { return gitsec.Allowed(p, u.allow) })
	if len(exposed) > 0 {
		return fmt.Errorf("blocked by the security guard: this would restore a secret to a tracked file (%s); add it to security.allow_paths if that is intended",
			strings.Join(exposed, ", "))
	}
	return nil
}

// exposes reports a restored body holding a secret the current one does not.
func (u *UndoTool) exposes(ctx context.Context, f journal.File) bool {
	if ignored, err := u.repo.client.IgnoredPaths(ctx, []string{f.Path}); err == nil && ignored[f.Path] {
		return false
	}
	body, err := u.journal.Blob(u.repo.root, u.entry, f.AfterBlob)
	if err != nil {
		return false // apply reports the missing body
	}
	current := string(u.repo.readFile(f.Path).body)
	for _, line := range strings.Split(string(body), "\n") {
		if secret, ok := git.FindSecret(line); ok && !strings.Contains(current, secret) {
			return true
		}
	}
	return false
}
