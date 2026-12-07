package tool

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/gemini"
)

type WriteFileTool struct {
	spec
	repoRoot string
	repoSvc  *repository.Service
}

func NewWriteFile(repoRoot string, repoSvc *repository.Service) *WriteFileTool {
	return &WriteFileTool{
		spec: spec{
			name:        "write_file",
			description: "Write file content to the repository sandbox (requires confirmation)",
			confirm:     true,
			schema: &gemini.Schema{
				Type:        gemini.SchemaObject,
				Description: "Parameters for write_file",
				Properties: map[string]*gemini.Schema{
					"path":    {Type: gemini.SchemaString, Description: "Relative path of the file to write"},
					"content": {Type: gemini.SchemaString, Description: "Content to write into the file"},
				},
				Required: []string{"path", "content"},
			},
		},
		repoRoot: repoRoot,
		repoSvc:  repoSvc,
	}
}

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
