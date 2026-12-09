package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/llm"
)

// ReadFileTool reads a text file from the repository.
type ReadFileTool struct {
	spec
	repoRoot string
	repoSvc  *repository.Service
}

// NewReadFile constructs the file reader.
func NewReadFile(repoRoot string, repoSvc *repository.Service) *ReadFileTool {
	return &ReadFileTool{
		spec: spec{
			name:        "read_file",
			description: "Read file content from the repository sandbox",
			schema: &llm.Schema{
				Type:        llm.SchemaObject,
				Description: "Parameters for read_file",
				Properties: map[string]*llm.Schema{
					"path": {Type: llm.SchemaString, Description: "Relative path of the file to read"},
				},
				Required: []string{"path"},
			},
		},
		repoRoot: repoRoot,
		repoSvc:  repoSvc,
	}
}

// Run reads the requested file.
func (t *ReadFileTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	in, err := decodeArgs[struct {
		Path string `json:"path"`
	}](args)
	if err != nil {
		return Result{}, err
	}
	fc, err := t.repoSvc.ReadFile(ctx, t.repoRoot, in.Path)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: fc.Content, Truncated: fc.Truncated}, nil
}

// ListDirTool lists a repository directory.
type ListDirTool struct {
	spec
	repoRoot string
	repoSvc  *repository.Service
}

// NewListDir constructs the directory lister.
func NewListDir(repoRoot string, repoSvc *repository.Service) *ListDirTool {
	return &ListDirTool{
		spec: spec{
			name:        "list_dir",
			description: "List directory entries honoring .gitignore",
			schema: &llm.Schema{
				Type:        llm.SchemaObject,
				Description: "Parameters for list_dir",
				Properties: map[string]*llm.Schema{
					"path": {Type: llm.SchemaString, Description: "Relative path of the directory (default '.')"},
				},
			},
		},
		repoRoot: repoRoot,
		repoSvc:  repoSvc,
	}
}

// Run lists the requested directory.
func (t *ListDirTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	in := decodeArgsLenient[struct {
		Path string `json:"path"`
	}](args)
	entries, err := t.repoSvc.ListDir(ctx, t.repoRoot, in.Path)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	var sb strings.Builder
	for _, e := range entries {
		kind := "file"
		if e.IsDir {
			kind = "dir"
		}
		_, _ = fmt.Fprintf(&sb, "%s (%s, %d bytes)\n", e.Name, kind, e.Size)
	}
	return Result{Content: sb.String()}, nil
}
