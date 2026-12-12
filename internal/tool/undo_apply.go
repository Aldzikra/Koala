// undo_apply.go moves the repository from a change's before state to its after
// state. Undo applies the inverted change, redo the change itself.
package tool

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"

	"github.com/aldzikra/koala/internal/journal"
	"github.com/aldzikra/koala/pkg/git"
)

// apply assumes check passed. It orders ref work so that a branch exists before
// HEAD moves to it and is deleted only after HEAD left it. undo says which way
// the change is applied, so a hard reset only restores its worktree backup on
// the way back.
func (u *UndoTool) apply(ctx context.Context, c *journal.Change, undo bool) error {
	if err := u.applyRefs(ctx, *c); err != nil {
		return err
	}
	if err := u.applyReset(ctx, c.Reset, undo); err != nil {
		return err
	}
	for _, f := range c.Files {
		if err := u.applyFile(f); err != nil {
			return err
		}
	}
	for _, p := range c.Index {
		if err := u.repo.client.SetIndexEntry(ctx, p.Path, p.After); err != nil {
			return err
		}
	}
	return u.applyStash(ctx, c)
}

// applyReset moves HEAD for a reset entry. A hard reset restores the saved
// index and files only when it is being undone; redoing it discards them again.
func (u *UndoTool) applyReset(ctx context.Context, r *journal.Reset, undo bool) error {
	if r == nil {
		return nil
	}
	client := u.repo.client
	switch r.Mode {
	case "hard":
		if err := client.Reset(ctx, "hard", r.After, nil); err != nil {
			return err
		}
		if r.Worktree == "" || !undo {
			return nil
		}
		sha, err := client.ResolveRef(ctx, r.Worktree)
		if err != nil {
			return err
		}
		return client.StashApplyIndexed(ctx, sha)
	case "keep":
		return client.Reset(ctx, "keep", r.After, nil)
	default:
		// soft stops here. mixed restores its index entries in apply's loop.
		return client.Reset(ctx, "soft", r.After, nil)
	}
}

// renameOf pairs a removed and a created branch with the same tip.
func renameOf(refs []journal.Ref) (from, to string) {
	if len(refs) != 2 {
		return "", ""
	}
	a, b := refs[0], refs[1]
	if a.After != "" {
		a, b = b, a
	}
	if a.After == "" && b.Before == "" && a.Before == b.After {
		return a.Name, b.Name
	}
	return "", ""
}

func (u *UndoTool) applyRefs(ctx context.Context, c journal.Change) error {
	client := u.repo.client
	if from, to := renameOf(c.Refs); from != "" {
		return client.BranchRename(ctx, from, to)
	}
	for _, ref := range c.Refs {
		if ref.After != "" {
			if err := client.SetBranch(ctx, ref.Name, ref.After, ref.Before); err != nil {
				return err
			}
		}
	}
	if c.Head != nil {
		if err := client.Switch(ctx, c.Head.After); err != nil {
			return err
		}
	}
	for _, ref := range c.Refs {
		if ref.After == "" {
			if err := client.SetBranch(ctx, ref.Name, "", ref.Before); err != nil {
				return err
			}
		}
	}
	return nil
}

func (u *UndoTool) applyFile(f journal.File) error {
	root, err := os.OpenRoot(u.repo.root)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if f.AfterSHA == "" {
		err := root.Remove(f.Path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	body, err := u.journal.Blob(u.repo.root, u.entry, f.AfterBlob)
	if err != nil {
		return err
	}
	if hashBytes(body) != f.AfterSHA {
		return errors.New("the saved content of " + f.Path + " is corrupt")
	}
	if err := root.MkdirAll(path.Dir(f.Path), 0o750); err != nil {
		return err
	}
	temp := f.Path + ".koala-undo"
	if err := root.WriteFile(temp, body, os.FileMode(f.Mode)); err != nil {
		return err
	}
	return root.Rename(temp, f.Path)
}

// applyStash runs the stash operation. A repeated push creates a new commit,
// which is written back into c.
func (u *UndoTool) applyStash(ctx context.Context, c *journal.Change) error {
	if c.Stash == nil {
		return nil
	}
	client := u.repo.client
	switch c.Stash.Op {
	case journal.StashUnpush:
		return client.StashPopIndex(ctx)
	case journal.StashStore:
		return client.StashStore(ctx, c.Stash.SHA, c.Stash.Message)
	case journal.StashRemove:
		stashes, err := client.Stashes(ctx)
		if err != nil {
			return err
		}
		for i, s := range stashes {
			if s.Hash == c.Stash.SHA {
				return client.StashDrop(ctx, stashRef(i))
			}
		}
		return changed("the stash %s is gone", shortSHA(c.Stash.SHA))
	default:
		return u.pushAgain(ctx, c)
	}
}

func (u *UndoTool) pushAgain(ctx context.Context, c *journal.Change) error {
	if err := u.repo.client.Stash(ctx, git.StashOptions{Action: "push"}); err != nil {
		return err
	}
	stashes, err := u.repo.client.Stashes(ctx)
	if err != nil || len(stashes) == 0 {
		return errors.Join(errors.New("nothing was stashed"), err)
	}
	stash := *c.Stash
	stash.SHA, stash.Message = stashes[0].Hash, stashes[0].Message
	c.Stash = &stash
	return nil
}
