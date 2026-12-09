package tool

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/llm"
)

// WriteFileTool writes a file inside the repository sandbox.
type WriteFileTool struct {
	spec
	repoRoot string
	repoSvc  *repository.Service
}

// NewWriteFile constructs the file writer.
func NewWriteFile(repoRoot string, repoSvc *repository.Service) *WriteFileTool {
	return &WriteFileTool{
		spec: spec{
			name:        "write_file",
			description: "Write file content to the repository sandbox (requires confirmation)",
			confirm:     true,
			schema: &llm.Schema{
				Type:        llm.SchemaObject,
				Description: "Parameters for write_file",
				Properties: map[string]*llm.Schema{
					"path":    {Type: llm.SchemaString, Description: "Relative path of the file to write"},
					"content": {Type: llm.SchemaString, Description: "Content to write into the file"},
				},
				Required: []string{"path", "content"},
			},
		},
		repoRoot: repoRoot,
		repoSvc:  repoSvc,
	}
}

// Run writes the requested file.
func (t *WriteFileTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	in, err := decodeArgs[struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}](args)
	if err != nil {
		return Result{}, err
	}
	res, err := writeRepoFile(ctx, t.repoSvc, t.repoRoot, in.Path, in.Content)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	msg := fmt.Sprintf("Successfully wrote %d bytes to %s (created: %v)", res.Bytes, res.Path, res.Created)
	return Result{Content: msg}, nil
}

// writeRepoFile is the single sandboxed write path shared by write_file and
// readme_generate.
func writeRepoFile(ctx context.Context, repoSvc *repository.Service, root, relPath, content string) (repository.WriteResult, error) {
	return repoSvc.WriteFile(ctx, root, relPath, content)
}
