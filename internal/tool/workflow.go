// workflow.go defines the workflow_generate tool.
package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
)

// WorkflowTool scans project facts and writes GitHub Actions workflow files.
type WorkflowTool struct {
	spec
	repoRoot  string
	repoSvc   *repository.Service
	gitClient *git.Client
	templates fs.FS
}

// NewWorkflowGenerate creates the workflow generator. Templates must contain
// workflows/{go,node,rust,python}.yml.
func NewWorkflowGenerate(repoRoot string, repoSvc *repository.Service, gitClient *git.Client, templates fs.FS) *WorkflowTool {
	return &WorkflowTool{
		spec: spec{
			name:        "workflow_generate",
			description: "Generate GitHub Actions workflows from repository facts: scan plans ci, pr-checks, and release files, then write validates YAML and previews the diff (write requires confirmation)",
			confirm:     true,
			schema: &llm.Schema{
				Type: llm.SchemaObject,
				Properties: map[string]*llm.Schema{
					"mode": {
						Type:        llm.SchemaString,
						Enum:        []string{"scan", "write"},
						Description: "scan plans the files; write saves them",
					},
					"workflow": {
						Type:        llm.SchemaString,
						Enum:        []string{"ci", "pr-checks", "release", "all"},
						Description: "Workflow to write: ci (default), pr-checks, release, or all",
					},
					"overwrite": {
						Type:        llm.SchemaBoolean,
						Description: "Replace an existing workflow file (default false)",
					},
					"matrix_os": {
						Type:        llm.SchemaArray,
						Items:       &llm.Schema{Type: llm.SchemaString},
						Description: "Run jobs on this OS matrix, for example ubuntu-latest, windows-latest (default: ubuntu-latest only)",
					},
					"security": {
						Type:        llm.SchemaBoolean,
						Description: "Add a security job that runs koala security, or gitleaks when koala is not installed",
					},
				},
				Required: []string{"mode"},
			},
		},
		repoRoot:  repoRoot,
		repoSvc:   repoSvc,
		gitClient: gitClient,
		templates: templates,
	}
}

type workflowArgs struct {
	Mode      string   `json:"mode"`
	Workflow  string   `json:"workflow"`
	Overwrite bool     `json:"overwrite"`
	MatrixOS  []string `json:"matrix_os"`
	Security  bool     `json:"security"`
}

// NeedsConfirmation keeps scan approval-free and requires approval for writes.
func (t *WorkflowTool) NeedsConfirmation(raw json.RawMessage) bool {
	in, err := decodeArgs[workflowArgs](raw)
	if err != nil {
		return true
	}
	return strings.TrimSpace(in.Mode) != "scan"
}

// Run dispatches scan or write.
func (t *WorkflowTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	in, err := decodeArgs[workflowArgs](raw)
	if err != nil {
		return Result{}, err
	}
	switch strings.TrimSpace(in.Mode) {
	case "scan":
		return t.scan(ctx)
	case "write":
		return t.write(ctx, in)
	case "":
		return Result{Error: "mode is required (scan or write)"}, nil
	default:
		return Result{Error: fmt.Sprintf("unknown mode %q (use scan or write)", in.Mode)}, nil
	}
}
