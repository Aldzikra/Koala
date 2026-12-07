package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/gemini"
)

type ReadFileTool struct {
	spec
	repoRoot string
	repoSvc  *repository.Service
}

func NewReadFile(repoRoot string, repoSvc *repository.Service) *ReadFileTool {
	return &ReadFileTool{
		spec: spec{
			name:        "read_file",
			description: "Read file content from the repository sandbox",
			schema: &gemini.Schema{
				Type:        gemini.SchemaObject,
				Description: "Parameters for read_file",
				Properties: map[string]*gemini.Schema{
					"path": {Type: gemini.SchemaString, Description: "Relative path of the file to read"},
				},
				Required: []string{"path"},
			},
		},
		repoRoot: repoRoot,
		repoSvc:  repoSvc,
	}
}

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

type ListDirTool struct {
	spec
	repoRoot string
	repoSvc  *repository.Service
}

func NewListDir(repoRoot string, repoSvc *repository.Service) *ListDirTool {
	return &ListDirTool{
		spec: spec{
			name:        "list_dir",
			description: "List directory entries honoring .gitignore",
			schema: &gemini.Schema{
				Type:        gemini.SchemaObject,
				Description: "Parameters for list_dir",
				Properties: map[string]*gemini.Schema{
					"path": {Type: gemini.SchemaString, Description: "Relative path of the directory (default '.')"},
				},
			},
		},
		repoRoot: repoRoot,
		repoSvc:  repoSvc,
	}
}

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

type GrepTool struct {
	spec
	repoRoot string
	repoSvc  *repository.Service
}

func NewGrep(repoRoot string, repoSvc *repository.Service) *GrepTool {
	return &GrepTool{
		spec: spec{
			name:        "grep",
			description: "Search text in repository files using regular expressions",
			schema: &gemini.Schema{
				Type:        gemini.SchemaObject,
				Description: "Parameters for grep",
				Properties: map[string]*gemini.Schema{
					"pattern":          {Type: gemini.SchemaString, Description: "Regular expression pattern to search"},
					"case_insensitive": {Type: gemini.SchemaBoolean, Description: "Case insensitive search"},
				},
				Required: []string{"pattern"},
			},
		},
		repoRoot: repoRoot,
		repoSvc:  repoSvc,
	}
}

func (t *GrepTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	in, err := decodeArgs[struct {
		Pattern         string `json:"pattern"`
		CaseInsensitive bool   `json:"case_insensitive"`
	}](args)
	if err != nil {
		return Result{}, err
	}
	res, err := t.repoSvc.Grep(ctx, t.repoRoot, repository.GrepOptions{
		Pattern:         in.Pattern,
		CaseInsensitive: in.CaseInsensitive,
	})
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	var sb strings.Builder
	for _, m := range res.Matches {
		_, _ = fmt.Fprintf(&sb, "%s:%d: %s\n", m.Path, m.Line, m.Text)
	}
	return Result{Content: sb.String(), Truncated: res.Truncated}, nil
}
