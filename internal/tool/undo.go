// undo.go defines the undo tool: it lists the journal, reverts one entry, and
// redoes the latest undo.
package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/aldzikra/koala/internal/journal"
	"github.com/aldzikra/koala/pkg/llm"
)

const undoListLimit = 10

// UndoTool reverts journalled actions after verifying nothing changed since.
type UndoTool struct {
	spec
	repo    journalRepo
	journal *journal.Service
	allow   []string
	// entry is the journal entry whose saved bodies are being read.
	entry int64
	// ofConflict is set while undoing conflict_resolve, which may put a
	// conflicted file back.
	ofConflict bool
}

func newUndo(repo journalRepo, svc *journal.Service, allow []string) *UndoTool {
	return &UndoTool{
		spec: spec{
			name:        "undo",
			description: "Undo Koala's own actions from its journal. list shows recent actions; undo reverts one (id, or last=true); redo reapplies the latest undo. Use this when the user asks to undo or cancel something. Remote actions cannot be undone",
			confirm:     true,
			schema: &llm.Schema{
				Type: llm.SchemaObject,
				Properties: map[string]*llm.Schema{
					"action": {Type: llm.SchemaString, Enum: []string{"list", "undo", "redo"}},
					"id":     {Type: llm.SchemaInteger, Description: "Entry number from list (undo)"},
					"last":   {Type: llm.SchemaBoolean, Description: "Undo the newest action that can be undone"},
					"revert": {Type: llm.SchemaBoolean, Description: "For a pushed commit: create a git revert commit instead"},
				},
				Required: []string{"action"},
			},
		},
		repo: repo, journal: svc, allow: allow,
	}
}

type undoArgs struct {
	Action string `json:"action"`
	ID     int64  `json:"id"`
	Last   bool   `json:"last"`
	Revert bool   `json:"revert"`
}

// NeedsConfirmation keeps the list approval-free.
func (u *UndoTool) NeedsConfirmation(raw json.RawMessage) bool {
	in, err := decodeArgs[undoArgs](raw)
	return err != nil || strings.TrimSpace(in.Action) != "list"
}

// RequiresExplicitApproval asks again even in allow-all mode.
func (u *UndoTool) RequiresExplicitApproval(raw json.RawMessage) bool {
	return u.NeedsConfirmation(raw)
}

// Run dispatches an undo action.
func (u *UndoTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	in, err := decodeArgs[undoArgs](raw)
	if err != nil {
		return Result{}, err
	}
	// One tool value serves every call; work on a copy so entry is per call.
	call := *u
	handlers := map[string]func(context.Context, undoArgs) (string, error){
		"list": call.list, "undo": call.undo, "redo": call.redo,
	}
	handler, ok := handlers[strings.TrimSpace(in.Action)]
	if !ok {
		return Result{Error: fmt.Sprintf("unknown action %q (use list, undo, or redo)", in.Action)}, nil
	}
	out, err := handler(ctx, in)
	var pushed pushedError
	if errors.As(err, &pushed) {
		return Result{Error: err.Error() + ". To add a commit that reverses it instead, call undo with revert=true (/undo <id> revert)"}, nil
	}
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: out}, nil
}

func (u *UndoTool) list(ctx context.Context, _ undoArgs) (string, error) {
	entries, err := u.journal.List(ctx, u.repo.root, undoListLimit)
	if err != nil {
		return "", err
	}
	if len(entries) == 0 {
		return "no actions recorded yet", nil
	}
	lines := make([]string, len(entries))
	for i, e := range entries {
		lines[i] = "#" + strconv.FormatInt(e.ID, 10) + "  " + e.CreatedAt.Format("15:04") +
			"  " + e.Tool + "  " + e.Summary + "  " + entryStatus(e)
	}
	return strings.Join(lines, "\n"), nil
}

func entryStatus(e journal.Entry) string {
	switch {
	case e.Kind == journal.KindRemote:
		return "✗ remote — cannot undo (" + e.Data.Advice + ")"
	case e.Undone():
		return "↶ undone"
	case e.Kind == journal.KindUndo:
		return "↷ redoable"
	case !e.Data.Undoable:
		return "✗ not undoable (" + e.Data.Reason + ")"
	}
	return "✓ undoable"
}

// find returns the entry an undo request names.
func (u *UndoTool) find(ctx context.Context, in undoArgs) (journal.Entry, error) {
	if in.ID > 0 {
		e, err := u.journal.Get(ctx, u.repo.root, in.ID)
		if err != nil {
			return e, err
		}
		return e, refusal(e)
	}
	if !in.Last {
		return journal.Entry{}, errors.New("pass id, or last=true")
	}
	entries, err := u.journal.List(ctx, u.repo.root, 0)
	if err != nil {
		return journal.Entry{}, err
	}
	for _, e := range entries {
		if e.Undoable() {
			return e, nil
		}
	}
	return journal.Entry{}, errors.New("there is nothing to undo")
}

// refusal explains why an entry can never be undone.
func refusal(e journal.Entry) error {
	switch {
	case e.Kind == journal.KindRemote:
		return fmt.Errorf("#%d is remote — cannot undo; %s", e.ID, e.Data.Advice)
	case e.Kind == journal.KindUndo:
		return fmt.Errorf("#%d is an undo; use redo", e.ID)
	case e.Undone():
		return fmt.Errorf("#%d is already undone", e.ID)
	case !e.Data.Undoable:
		return fmt.Errorf("#%d cannot be undone: %s", e.ID, e.Data.Reason)
	}
	return nil
}

// ordered refuses to change an object that a newer live action also touched.
func (u *UndoTool) ordered(ctx context.Context, after int64, change journal.Change) error {
	entries, err := u.journal.List(ctx, u.repo.root, 0)
	if err != nil {
		return err
	}
	objects := change.Objects()
	for _, e := range entries { // newest first
		if e.ID <= after || !e.Undoable() {
			continue
		}
		for object := range e.Data.Objects() {
			if objects[object] {
				return fmt.Errorf("undo #%d first: it changed the same %s later (%s)", e.ID, object, e.Summary)
			}
		}
	}
	return nil
}

func (u *UndoTool) undo(ctx context.Context, in undoArgs) (string, error) {
	entry, err := u.find(ctx, in)
	if err != nil {
		return "", err
	}
	if err := u.ordered(ctx, entry.ID, entry.Data); err != nil {
		return "", err
	}
	u.entry, u.ofConflict = entry.ID, entry.Tool == conflictTool
	change := entry.Data.Invert()
	err = u.check(ctx, change, true)
	var pushed pushedError
	if errors.As(err, &pushed) && in.Revert {
		return u.revert(ctx, entry, pushed.sha)
	}
	if err != nil {
		return "", err
	}
	if err := u.apply(ctx, &change, true); err != nil {
		return "", fmt.Errorf("undo #%d failed: %w", entry.ID, err)
	}
	id, err := u.journal.Record(ctx, journal.Entry{
		RepoRoot: u.repo.root, Tool: u.name, Action: "undo", Kind: journal.KindUndo,
		Summary: fmt.Sprintf("undid #%d: %s", entry.ID, entry.Summary),
		Data:    journal.Change{Target: entry.ID},
	}, nil)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("undid #%d %s: %s", entry.ID, entry.Tool, entry.Summary), u.journal.MarkUndone(ctx, entry.ID, id)
}

// latestUndo finds the undo that redo would reverse and the entry it reverted.
func (u *UndoTool) latestUndo(ctx context.Context) (journal.Entry, journal.Entry, error) {
	var none journal.Entry
	entries, err := u.journal.List(ctx, u.repo.root, 0)
	if err != nil {
		return none, none, err
	}
	for _, e := range entries {
		if e.Kind == journal.KindUndo && !e.Undone() {
			target, err := u.journal.Get(ctx, u.repo.root, e.Data.Target)
			return e, target, err
		}
	}
	return none, none, errors.New("there is nothing to redo")
}

func (u *UndoTool) redo(ctx context.Context, _ undoArgs) (string, error) {
	undo, entry, err := u.latestUndo(ctx)
	if err != nil {
		return "", err
	}
	if err := u.ordered(ctx, undo.ID, entry.Data); err != nil {
		return "", err
	}
	u.entry, u.ofConflict = entry.ID, entry.Tool == conflictTool
	change := entry.Data
	if err := u.check(ctx, change, false); err != nil {
		return "", err
	}
	if err := u.apply(ctx, &change, false); err != nil {
		return "", fmt.Errorf("redo #%d failed: %w", entry.ID, err)
	}
	err = errors.Join(
		u.journal.UpdateData(ctx, entry.ID, change),
		u.journal.Reactivate(ctx, entry.ID),
		u.journal.MarkUndone(ctx, undo.ID, entry.ID),
	)
	return fmt.Sprintf("redid #%d %s: %s", entry.ID, entry.Tool, entry.Summary), err
}
