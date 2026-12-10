package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/llm"
)

// ApplyChangesTool applies a validated multi-file transaction.
type ApplyChangesTool struct {
	spec
	runner *changeRunner
	store  *ChangeStore
}

// NewApplyChanges constructs the transactional editor.
func NewApplyChanges(repoRoot string, repoSvc *repository.Service, store *ChangeStore) *ApplyChangesTool {
	return &ApplyChangesTool{
		spec: spec{
			name:        "apply_changes",
			description: "Apply edits, creates, renames, and deletes as one all-or-nothing transaction with a rollback token (requires confirmation)",
			confirm:     true,
			schema:      applyChangesSchema(),
		},
		runner: newChangeRunner(repoRoot, repoSvc, store),
		store:  store,
	}
}

func applyChangesSchema() *llm.Schema {
	changeSchema := &llm.Schema{
		Type: llm.SchemaObject,
		Properties: map[string]*llm.Schema{
			"op":      {Type: llm.SchemaString, Enum: []string{"edit", "create", "delete", "rename"}, Description: "Transaction operation"},
			"path":    {Type: llm.SchemaString, Description: "Repository-relative source path"},
			"to":      {Type: llm.SchemaString, Description: "New path for op=rename"},
			"content": {Type: llm.SchemaString, Description: "Complete content for op=create"},
			"edits": {
				Type:        llm.SchemaArray,
				Description: "Exact replacements for op=edit; each old text must be unique",
				Items: &llm.Schema{
					Type: llm.SchemaObject,
					Properties: map[string]*llm.Schema{
						"old": {Type: llm.SchemaString},
						"new": {Type: llm.SchemaString},
					},
					Required: []string{"old", "new"},
				},
			},
		},
		Required: []string{"op", "path"},
	}
	return &llm.Schema{
		Type:        llm.SchemaObject,
		Description: "Parameters for apply_changes",
		Properties: map[string]*llm.Schema{
			"changes":  {Type: llm.SchemaArray, Items: changeSchema, Description: "Operations applied together"},
			"rollback": {Type: llm.SchemaString, Description: "Rollback token from a previous change; when set, changes must be empty"},
		},
	}
}

type applyChangesArgs struct {
	Changes  []Change `json:"changes"`
	Rollback string   `json:"rollback"`
}

// Run applies or rolls back a transaction.
func (t *ApplyChangesTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	in, err := decodeArgs[applyChangesArgs](raw)
	if err != nil {
		return Result{}, err
	}
	if token := strings.TrimSpace(in.Rollback); token != "" {
		return t.rollback(ctx, token, in.Changes)
	}
	outcome, err := t.runner.apply(ctx, in.Changes, nil)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: fmt.Sprintf("%s\nrollback token: %s", outcome.summary(), outcome.token)}, nil
}

func (t *ApplyChangesTool) rollback(ctx context.Context, token string, changes []Change) (Result, error) {
	if len(changes) > 0 {
		return Result{Error: "rollback cannot be combined with changes"}, nil
	}
	message, err := t.store.Rollback(ctx, t.runner.repoSvc, t.runner.gitClient, t.runner.repoRoot, token)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: message}, nil
}
