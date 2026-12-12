// Package journal records state-changing tool calls and the data needed to
// undo them. File bodies live on disk with mode 0600, never in the database.
package journal

import "time"

// Entry kinds.
const (
	KindAction = "action"
	KindUndo   = "undo"
	KindRemote = "remote"
)

// Stash operations; each has an inverse.
const (
	StashPush   = "push"
	StashUnpush = "unpush"
	StashRemove = "remove"
	StashStore  = "store"
)

// Entry is one journalled action.
type Entry struct {
	ID        int64
	RepoRoot  string
	SessionID string
	CreatedAt time.Time
	Tool      string
	Action    string
	Summary   string
	Kind      string
	Data      Change
	UndoneAt  *time.Time
	UndoneBy  int64
}

// Undone reports whether the entry was already reverted.
func (e Entry) Undone() bool { return e.UndoneAt != nil }

// Undoable reports whether the entry is a local action that can still be undone.
func (e Entry) Undoable() bool {
	return e.Kind == KindAction && e.Data.Undoable && !e.Undone()
}

// Change is the state transition of one action: every part holds its value
// before and after, so undo and redo are the same operation in two directions.
type Change struct {
	Undoable bool   `json:"undoable"`
	Reason   string `json:"reason,omitempty"`
	Advice   string `json:"advice,omitempty"`
	// Target is the entry an undo entry reverted.
	Target int64 `json:"target,omitempty"`

	Head  *Move       `json:"head,omitempty"`
	Refs  []Ref       `json:"refs,omitempty"`
	Index []IndexPath `json:"index,omitempty"`
	// IndexHead is the HEAD commit the index changes were made on.
	IndexHead string   `json:"index_head,omitempty"`
	Files     []File   `json:"files,omitempty"`
	Stash     *Stash   `json:"stash,omitempty"`
	Committed []string `json:"committed,omitempty"`
	Reset     *Reset   `json:"reset,omitempty"`
}

// Reset is a git reset that moved HEAD. Before is the old tip, After the new
// one, and Branch the checked out branch it moved. Backup names the ref holding
// the old tip; Worktree names the ref holding the discarded index and files.
type Reset struct {
	Mode     string `json:"mode"`
	Branch   string `json:"branch,omitempty"`
	Before   string `json:"before"`
	After    string `json:"after"`
	Backup   string `json:"backup,omitempty"`
	Worktree string `json:"worktree,omitempty"`
}

// Move is a change of the checked out branch.
type Move struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

// Ref is a local branch tip; an empty hash means the branch does not exist.
type Ref struct {
	Name   string `json:"name"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// IndexPath is one index entry as "mode hash"; empty means absent.
type IndexPath struct {
	Path   string `json:"path"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// File is one working tree file. An empty hash means the file does not exist.
// The blob names point at the saved bodies.
type File struct {
	Path       string `json:"path"`
	Mode       uint32 `json:"mode,omitempty"`
	BeforeSHA  string `json:"before_sha,omitempty"`
	AfterSHA   string `json:"after_sha,omitempty"`
	BeforeBlob string `json:"before_blob,omitempty"`
	AfterBlob  string `json:"after_blob,omitempty"`
}

// Stash is a stash entry that was added or removed.
type Stash struct {
	Op      string `json:"op"`
	SHA     string `json:"sha"`
	Message string `json:"message,omitempty"`
}

// Empty reports whether nothing changed.
func (c Change) Empty() bool {
	return c.Head == nil && c.Stash == nil && c.Reset == nil &&
		len(c.Refs) == 0 && len(c.Index) == 0 && len(c.Files) == 0
}

var stashInverse = map[string]string{
	StashPush: StashUnpush, StashUnpush: StashPush,
	StashRemove: StashStore, StashStore: StashRemove,
}

// Invert returns the change that leads from the after state back to before.
func (c Change) Invert() Change {
	out := c
	if c.Head != nil {
		out.Head = &Move{Before: c.Head.After, After: c.Head.Before}
	}
	out.Refs = append([]Ref(nil), c.Refs...)
	for i, r := range out.Refs {
		out.Refs[i].Before, out.Refs[i].After = r.After, r.Before
	}
	out.Index = append([]IndexPath(nil), c.Index...)
	for i, p := range out.Index {
		out.Index[i].Before, out.Index[i].After = p.After, p.Before
	}
	out.Files = append([]File(nil), c.Files...)
	for i, f := range out.Files {
		out.Files[i].BeforeSHA, out.Files[i].AfterSHA = f.AfterSHA, f.BeforeSHA
		out.Files[i].BeforeBlob, out.Files[i].AfterBlob = f.AfterBlob, f.BeforeBlob
	}
	if c.Stash != nil {
		stash := *c.Stash
		stash.Op = stashInverse[stash.Op]
		out.Stash = &stash
	}
	if c.Reset != nil {
		reset := *c.Reset
		reset.Before, reset.After = reset.After, reset.Before
		out.Reset = &reset
	}
	return out
}

// Objects names what the change touched, for ordering undos.
func (c Change) Objects() map[string]bool {
	objects := make(map[string]bool)
	if c.Head != nil {
		objects["head"] = true
	}
	for _, r := range c.Refs {
		objects["branch:"+r.Name] = true
	}
	for _, p := range c.Index {
		objects["index:"+p.Path] = true
	}
	for _, path := range c.Committed {
		objects["index:"+path] = true
	}
	for _, f := range c.Files {
		objects["file:"+f.Path] = true
	}
	if c.Stash != nil {
		objects["stash"] = true
	}
	if c.Reset != nil {
		objects["head"] = true
	}
	return objects
}
