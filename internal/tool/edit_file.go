package tool

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aldzikra/koala/internal/editplan"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/llm"
)

// EditFileTool applies exact replacements to one file.
type EditFileTool struct {
	spec
	runner *changeRunner
}

// NewEditFile constructs the precise editor.
func NewEditFile(repoRoot string, repoSvc *repository.Service, store *ChangeStore) *EditFileTool {
	return &EditFileTool{
		spec: spec{
			name:        "edit_file",
			description: "Replace unique text blocks in one file, or create a new file, with a unified diff preview (requires confirmation)",
			confirm:     true,
			schema: &llm.Schema{
				Type:        llm.SchemaObject,
				Description: "Parameters for edit_file",
				Properties: map[string]*llm.Schema{
					"path": {Type: llm.SchemaString, Description: "Repository-relative file to edit"},
					"edits": {
						Type:        llm.SchemaArray,
						Description: "Exact replacements; each old text must occur exactly once",
						Items: &llm.Schema{
							Type: llm.SchemaObject,
							Properties: map[string]*llm.Schema{
								"old": {Type: llm.SchemaString, Description: "Existing text, unique in the file"},
								"new": {Type: llm.SchemaString, Description: "Replacement text"},
							},
							Required: []string{"old", "new"},
						},
					},
					"create": {
						Type:        llm.SchemaBoolean,
						Description: "Create a new file instead of editing an existing one",
					},
					"content": {
						Type:        llm.SchemaString,
						Description: "Complete content when create=true",
					},
				},
				Required: []string{"path"},
			},
		},
		runner: newChangeRunner(repoRoot, repoSvc, store),
	}
}

type editFileArgs struct {
	Path    string          `json:"path"`
	Edits   []editplan.Edit `json:"edits"`
	Create  bool            `json:"create"`
	Content string          `json:"content"`
}

// Run applies the edits as one transaction.
func (t *EditFileTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	in, err := decodeArgs[editFileArgs](raw)
	if err != nil {
		return Result{}, err
	}
	change := Change{Path: in.Path, Edits: in.Edits}
	if in.Create {
		change.Op, change.Content = "create", in.Content
	} else {
		change.Op = "edit"
	}
	outcome, err := t.runner.apply(ctx, []Change{change}, nil)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: fmt.Sprintf("%s\nrollback token: %s", outcome.summary(), outcome.token)}, nil
}
