package tool

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/aldzikra/koala/internal/editplan"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
)

// Change is one operation in a multi-file transaction.
type Change struct {
	Op      string          `json:"op"` // edit, create, delete, rename
	Path    string          `json:"path"`
	To      string          `json:"to,omitempty"`
	Content string          `json:"content,omitempty"`
	Edits   []editplan.Edit `json:"edits,omitempty"`
}

// changeGuard can veto the final body of a file. docs_generate uses it to
// reject any edit that touches code.
type changeGuard func(path, before string, existed bool, after string) error

// preparedChange is one validated operation with its final content.
type preparedChange struct {
	spec  Change
	op    string
	final string
}

// preparedTransaction holds validated operations and the undo snapshot.
type preparedTransaction struct {
	changes  []preparedChange
	snapshot *changeSnapshot
}

// changeRunner owns the sandboxed, all-or-nothing write path.
type changeRunner struct {
	repoRoot  string
	repoSvc   *repository.Service
	gitClient *git.Client
	store     *ChangeStore
}

func newChangeRunner(repoRoot string, repoSvc *repository.Service, store *ChangeStore) *changeRunner {
	return &changeRunner{
		repoRoot:  repoRoot,
		repoSvc:   repoSvc,
		gitClient: git.New(repoRoot),
		store:     store,
	}
}

// prepare validates every operation in memory before anything is written.
func (r *changeRunner) prepare(ctx context.Context, changes []Change, guard changeGuard) (*preparedTransaction, error) {
	if len(changes) == 0 {
		return nil, errors.New("changes must contain at least one operation")
	}
	txn := &preparedTransaction{snapshot: &changeSnapshot{before: make(map[string]*string)}}
	seen := make(map[string]bool)
	for i, change := range changes {
		if err := r.prepareOne(ctx, txn, seen, change, i+1, guard); err != nil {
			return nil, err
		}
	}
	return txn, nil
}

func (r *changeRunner) prepareOne(ctx context.Context, txn *preparedTransaction, seen map[string]bool, change Change, index int, guard changeGuard) error {
	op := strings.ToLower(strings.TrimSpace(change.Op))
	switch op {
	case "edit":
		return r.prepareEdit(ctx, txn, seen, change, index, guard)
	case "create":
		return r.prepareCreate(ctx, txn, seen, change, index, guard)
	case "delete":
		return r.prepareDelete(ctx, txn, seen, change, index, guard)
	case "rename":
		return r.prepareRename(ctx, txn, seen, change, index, guard)
	default:
		return fmt.Errorf("change %d: op must be edit, create, delete, or rename", index)
	}
}

func (r *changeRunner) prepareEdit(ctx context.Context, txn *preparedTransaction, seen map[string]bool, change Change, index int, guard changeGuard) error {
	path, err := r.writePath(change.Path)
	if err != nil {
		return fmt.Errorf("change %d: %w", index, err)
	}
	if err := claimPath(seen, path); err != nil {
		return fmt.Errorf("change %d: %w", index, err)
	}
	before, exists, err := r.read(ctx, path)
	if err != nil {
		return fmt.Errorf("change %d: %w", index, err)
	}
	if !exists {
		return fmt.Errorf("change %d: %s does not exist; use op=create", index, path)
	}
	if len(change.Edits) == 0 {
		return fmt.Errorf("change %d: edits must not be empty", index)
	}
	after, err := editplan.ApplyEdits(before, change.Edits)
	if err != nil {
		return fmt.Errorf("change %d (%s): %w", index, path, err)
	}
	if guard != nil {
		if err := guard(path, before, true, after); err != nil {
			return fmt.Errorf("change %d (%s): %w", index, path, err)
		}
	}
	change.Path = path
	txn.changes = append(txn.changes, preparedChange{spec: change, op: "edit", final: after})
	txn.snapshot.before[path] = &before
	return nil
}

func (r *changeRunner) prepareCreate(ctx context.Context, txn *preparedTransaction, seen map[string]bool, change Change, index int, guard changeGuard) error {
	path, err := r.writePath(change.Path)
	if err != nil {
		return fmt.Errorf("change %d: %w", index, err)
	}
	if err := claimPath(seen, path); err != nil {
		return fmt.Errorf("change %d: %w", index, err)
	}
	if _, exists, err := r.read(ctx, path); err != nil {
		return fmt.Errorf("change %d: %w", index, err)
	} else if exists {
		return fmt.Errorf("change %d: %s already exists", index, path)
	}
	if guard != nil {
		if err := guard(path, "", false, change.Content); err != nil {
			return fmt.Errorf("change %d (%s): %w", index, path, err)
		}
	}
	change.Path = path
	txn.changes = append(txn.changes, preparedChange{spec: change, op: "create", final: change.Content})
	txn.snapshot.before[path] = nil
	txn.snapshot.created = append(txn.snapshot.created, path)
	return nil
}

func (r *changeRunner) prepareDelete(ctx context.Context, txn *preparedTransaction, seen map[string]bool, change Change, index int, guard changeGuard) error {
	path, err := r.writePath(change.Path)
	if err != nil {
		return fmt.Errorf("change %d: %w", index, err)
	}
	if err := claimPath(seen, path); err != nil {
		return fmt.Errorf("change %d: %w", index, err)
	}
	before, exists, err := r.read(ctx, path)
	if err != nil {
		return fmt.Errorf("change %d: %w", index, err)
	}
	if !exists {
		return fmt.Errorf("change %d: %s does not exist", index, path)
	}
	if guard != nil {
		if err := guard(path, before, true, ""); err != nil {
			return fmt.Errorf("change %d (%s): %w", index, path, err)
		}
	}
	change.Path = path
	txn.changes = append(txn.changes, preparedChange{spec: change, op: "delete"})
	txn.snapshot.before[path] = &before
	return nil
}

func (r *changeRunner) prepareRename(ctx context.Context, txn *preparedTransaction, seen map[string]bool, change Change, index int, guard changeGuard) error {
	from, err := r.writePath(change.Path)
	if err != nil {
		return fmt.Errorf("change %d: %w", index, err)
	}
	to, err := r.writePath(change.To)
	if err != nil {
		return fmt.Errorf("change %d: %w", index, err)
	}
	if from == to {
		return fmt.Errorf("change %d: rename source and target are the same", index)
	}
	for _, path := range []string{from, to} {
		if err := claimPath(seen, path); err != nil {
			return fmt.Errorf("change %d: %w", index, err)
		}
	}
	before, exists, err := r.read(ctx, from)
	if err != nil {
		return fmt.Errorf("change %d: %w", index, err)
	}
	if !exists {
		return fmt.Errorf("change %d: %s does not exist", index, from)
	}
	if _, targetExists, err := r.read(ctx, to); err != nil {
		return fmt.Errorf("change %d: %w", index, err)
	} else if targetExists {
		return fmt.Errorf("change %d: %s already exists", index, to)
	}
	if guard != nil {
		if err := guard(from, before, true, ""); err != nil {
			return fmt.Errorf("change %d (%s): %w", index, from, err)
		}
	}
	change.Path, change.To = from, to
	txn.changes = append(txn.changes, preparedChange{spec: change, op: "rename"})
	txn.snapshot.before[from] = &before
	txn.snapshot.renames = append(txn.snapshot.renames, [2]string{from, to})
	return nil
}

// execute writes the transaction. Any failure rolls every changed file back
// before returning.
func (r *changeRunner) execute(ctx context.Context, txn *preparedTransaction) error {
	if err := r.applyAll(ctx, txn); err != nil {
		if rollbackErr := rollbackSnapshot(ctx, r.repoSvc, r.gitClient, r.repoRoot, txn.snapshot); rollbackErr != nil {
			return fmt.Errorf("%w (rollback incomplete: %w)", err, rollbackErr)
		}
		return fmt.Errorf("%w; every change was rolled back", err)
	}
	return nil
}

func (r *changeRunner) applyAll(ctx context.Context, txn *preparedTransaction) error {
	for _, change := range txn.changes {
		if change.op != "rename" {
			continue
		}
		if err := r.gitClient.Move(ctx, change.spec.Path, change.spec.To); err != nil {
			return err
		}
	}
	for _, change := range txn.changes {
		switch change.op {
		case "create", "edit":
			if _, err := r.repoSvc.WriteFile(ctx, r.repoRoot, change.spec.Path, change.final); err != nil {
				return err
			}
		case "delete":
			if err := r.repoSvc.DeleteFile(ctx, r.repoRoot, change.spec.Path); err != nil {
				return err
			}
		}
	}
	return nil
}

// changeOutcome describes one applied transaction.
type changeOutcome struct {
	token   string
	files   int
	added   int
	removed int
}

// summary matches the diff stat style used by the TUI.
func (o changeOutcome) summary() string {
	return fmt.Sprintf("%d files · +%d -%d", o.files, o.added, o.removed)
}

// apply prepares, executes, and records one transaction.
func (r *changeRunner) apply(ctx context.Context, changes []Change, guard changeGuard) (changeOutcome, error) {
	txn, err := r.prepare(ctx, changes, guard)
	if err != nil {
		return changeOutcome{}, err
	}
	if err := r.execute(ctx, txn); err != nil {
		return changeOutcome{}, err
	}
	outcome := changeOutcome{token: r.store.save(txn.snapshot), files: len(txn.changes)}
	for _, change := range txn.changes {
		before := ""
		if body := txn.snapshot.before[change.spec.Path]; body != nil {
			before = *body
		}
		switch change.op {
		case "edit", "create":
			added, removed := editplan.Stats(before, change.final)
			outcome.added += added
			outcome.removed += removed
		case "delete":
			outcome.removed += lineCount(before)
		}
	}
	return outcome, nil
}

func (r *changeRunner) writePath(raw string) (string, error) {
	return r.repoSvc.ResolveWrite(r.repoRoot, raw)
}

// read returns a file body, treating a missing file as (\"\", false, nil).
func (r *changeRunner) read(ctx context.Context, path string) (string, bool, error) {
	file, err := r.repoSvc.ReadFile(ctx, r.repoRoot, path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	if file.Truncated {
		return "", false, fmt.Errorf("%s is too large to edit safely", path)
	}
	return file.Content, true, nil
}

func claimPath(seen map[string]bool, path string) error {
	if seen[path] {
		return fmt.Errorf("%s appears more than once in the transaction", path)
	}
	seen[path] = true
	return nil
}

func restoreBody(ctx context.Context, repoSvc *repository.Service, root, path string, body *string, problems *[]error) {
	if body == nil {
		return
	}
	if _, err := repoSvc.WriteFile(ctx, root, path, *body); err != nil {
		*problems = append(*problems, fmt.Errorf("restore %s: %w", path, err))
	}
}
