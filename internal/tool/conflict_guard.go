// conflict_guard.go stops every other writer from touching a file that is
// still in conflict. It runs inside Run, so no permission mode skips it.
package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/aldzikra/koala/internal/conflict"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
)

// writers are the tools that put content into files. conflict_resolve is not
// among them: it is the one way to write a conflicted path.
var writers = map[string]bool{
	"write_file": true, "edit_file": true, "apply_changes": true, "docs_generate": true,
	"readme_generate": true, "workflow_generate": true, "security_check": true,
}

type conflictGuard struct {
	repo  journalRepo
	store *ChangeStore
}

func newConflictGuard(root string, repoSvc *repository.Service, store *ChangeStore) *conflictGuard {
	return &conflictGuard{repo: journalRepo{root: root, repoSvc: repoSvc, client: git.New(root)}, store: store}
}

type conflictGuarded struct {
	Tool
	guard *conflictGuard
}

func (g *conflictGuard) wrap(tools []Tool) []Tool {
	for i, t := range tools {
		if writers[t.Name()] {
			tools[i] = conflictGuarded{Tool: t, guard: g}
		}
	}
	return tools
}

// Unwrap returns the guarded tool.
func (t conflictGuarded) Unwrap() Tool { return t.Tool }

// NeedsConfirmation forwards the wrapped tool's policy.
func (t conflictGuarded) NeedsConfirmation(raw json.RawMessage) bool {
	return NeedsConfirmation(t.Tool, raw)
}

// RequiresExplicitApproval forwards the wrapped tool's policy.
func (t conflictGuarded) RequiresExplicitApproval(raw json.RawMessage) bool {
	return RequiresExplicitApproval(t.Tool, raw)
}

// Run refuses a call that would write a conflicted file.
func (t conflictGuarded) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	scope := scopeOf(t.Name(), raw, t.guard.store)
	if err := t.guard.repo.refuseConflicted(ctx, t.guard.repo.paths(scope), scope.dirs); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return t.Tool.Run(ctx, raw)
}

// refuseConflicted rejects paths that are unmerged or still hold markers, and
// directories with an unmerged file in them.
func (r journalRepo) refuseConflicted(ctx context.Context, paths, dirs []string) error {
	if len(paths) == 0 && len(dirs) == 0 {
		return nil
	}
	var unmerged []string
	if _, err := r.client.GitPath(ctx, "HEAD"); err == nil {
		if unmerged, err = r.client.ConflictFiles(ctx); err != nil {
			return fmt.Errorf("blocked: cannot check for conflicts: %w", err)
		}
	}
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	for _, dir := range dirs {
		for _, file := range unmerged {
			if strings.HasPrefix(file, dir+"/") {
				paths = append(paths, file)
			}
		}
	}
	for _, path := range paths {
		if slices.Contains(unmerged, path) || sameAsAny(root, path, unmerged) {
			return conflictedError(path, "is in conflict")
		}
		if body, err := root.ReadFile(path); err == nil && conflict.HasMarkers(string(body)) {
			return conflictedError(path, "still holds conflict markers")
		}
	}
	return nil
}

// sameAsAny catches another name for a conflicted file, such as a symlink or a
// different letter case.
func sameAsAny(root *os.Root, path string, files []string) bool {
	info, err := root.Stat(path)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(files, func(file string) bool {
		other, err := root.Stat(file)
		return err == nil && os.SameFile(info, other)
	})
}

func conflictedError(path, state string) error {
	return fmt.Errorf("blocked: %s %s; resolve it with conflict_resolve (/resolve), not by writing the file", path, state)
}
