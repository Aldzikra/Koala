// journal_record.go wraps the state-changing tools so every successful call is
// journalled with the data needed to undo it.
package tool

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/aldzikra/koala/internal/journal"
)

type recorder struct {
	repo    journalRepo
	journal *journal.Service
	store   *ChangeStore
}

type recordedTool struct {
	Tool
	rec *recorder
}

var journalled = map[string]bool{
	"git_add": true, "git_commit": true, "git_switch": true, "git_stash": true,
	"git_push": true, "git_pull": true, "git_fetch": true, "git_ops": true,
	"github_ops": true, "security_check": true, "write_file": true, "edit_file": true,
	"apply_changes": true, "docs_generate": true, "readme_generate": true, "workflow_generate": true, "pr_review": true, "conflict_resolve": true,
}

func (r *recorder) wrap(tools []Tool) []Tool {
	for i, t := range tools {
		if journalled[t.Name()] {
			tools[i] = recordedTool{Tool: t, rec: r}
		}
	}
	return tools
}

// Unwrap returns the recorded tool.
func (t recordedTool) Unwrap() Tool { return t.Tool }

// NeedsConfirmation forwards the wrapped tool's policy.
func (t recordedTool) NeedsConfirmation(raw json.RawMessage) bool {
	return NeedsConfirmation(t.Tool, raw)
}

// RequiresExplicitApproval forwards the wrapped tool's policy.
func (t recordedTool) RequiresExplicitApproval(raw json.RawMessage) bool {
	return RequiresExplicitApproval(t.Tool, raw)
}

// Run executes the tool and journals what changed.
func (t recordedTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	scope := scopeOf(t.Name(), raw, t.rec.store)
	if own, ok := t.Tool.(interface {
		journalScope(raw json.RawMessage) journalScope
	}); ok {
		scope = own.journalScope(raw)
	}
	if !scope.local() && scope.remote == "" {
		return t.Tool.Run(ctx, raw)
	}
	paths := t.rec.repo.paths(scope)
	before, snapErr := t.rec.repo.snapshot(ctx, scope, paths)
	result, err := t.Tool.Run(ctx, raw)
	if err != nil || result.Error != "" {
		return result, err
	}
	if snapErr == nil && scope.local() {
		snapErr = t.rec.record(ctx, t.Name(), scope, before, paths)
	}
	if snapErr == nil && scope.remote != "" {
		snapErr = t.rec.recordRemote(ctx, t.Name(), scope, result.Content)
	}
	if snapErr != nil {
		result.Content += "\nundo journal: not recorded: " + snapErr.Error()
	}
	return result, nil
}

func (r *recorder) record(ctx context.Context, name string, scope journalScope, before repoSnapshot, paths []string) error {
	// Directory scopes may have gained files.
	after, err := r.repo.snapshot(ctx, scope, append(paths, r.repo.paths(journalScope{dirs: scope.dirs})...))
	if err != nil {
		return err
	}
	change, blobs := r.repo.diff(ctx, scope, before, after)
	if change.Empty() {
		return nil
	}
	_, err = r.journal.Record(ctx, journal.Entry{
		RepoRoot: r.repo.root, Tool: name, Action: scope.action,
		Kind: journal.KindAction, Summary: summarize(change), Data: change,
	}, blobs)
	return err
}

func (r *recorder) recordRemote(ctx context.Context, name string, scope journalScope, output string) error {
	// A cleanup that removed only the local branch touched nothing remote.
	if strings.HasPrefix(scope.action, "branch_cleanup") && !strings.Contains(output, "deleted "+cleanupRemote+"/") {
		return nil
	}
	summary := strings.TrimSpace(name + " " + scope.action)
	_, err := r.journal.Record(ctx, journal.Entry{
		RepoRoot: r.repo.root, Tool: name, Action: scope.action, Kind: journal.KindRemote,
		Summary: summary, Data: journal.Change{Advice: scope.remote},
	}, nil)
	return err
}
