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
	repoRoot string
	repoSvc  *repository.Service
}

func NewReadFile(repoRoot string, repoSvc *repository.Service) *ReadFileTool {
	return &ReadFileTool{repoRoot: repoRoot, repoSvc: repoSvc}
}

func (t *ReadFileTool) Name() string               { return "read_file" }
func (t *ReadFileTool) Description() string        { return "Read file content from the repository sandbox" }
func (t *ReadFileTool) RequiresConfirmation() bool { return false }
func (t *ReadFileTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type:        gemini.SchemaObject,
		Description: "Parameters for read_file",
		Properties: map[string]*gemini.Schema{
			"path": {Type: gemini.SchemaString, Description: "Relative path of the file to read"},
		},
		Required: []string{"path"},
	}
}

func (t *ReadFileTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	var in struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return Result{}, fmt.Errorf("invalid arguments: %w", err)
	}
	fc, err := t.repoSvc.ReadFile(ctx, t.repoRoot, in.Path)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: fc.Content, Truncated: fc.Truncated}, nil
}

type WriteFileTool struct {
	repoRoot string
	repoSvc  *repository.Service
}

func NewWriteFile(repoRoot string, repoSvc *repository.Service) *WriteFileTool {
	return &WriteFileTool{repoRoot: repoRoot, repoSvc: repoSvc}
}

func (t *WriteFileTool) Name() string { return "write_file" }
func (t *WriteFileTool) Description() string {
	return "Write file content to the repository sandbox (requires confirmation)"
}
func (t *WriteFileTool) RequiresConfirmation() bool { return true }
func (t *WriteFileTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type:        gemini.SchemaObject,
		Description: "Parameters for write_file",
		Properties: map[string]*gemini.Schema{
			"path":    {Type: gemini.SchemaString, Description: "Relative path of the file to write"},
			"content": {Type: gemini.SchemaString, Description: "Content to write into the file"},
		},
		Required: []string{"path", "content"},
	}
}

func (t *WriteFileTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	var in struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return Result{}, fmt.Errorf("invalid arguments: %w", err)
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
	repoRoot string
	repoSvc  *repository.Service
}

func NewListDir(repoRoot string, repoSvc *repository.Service) *ListDirTool {
	return &ListDirTool{repoRoot: repoRoot, repoSvc: repoSvc}
}

func (t *ListDirTool) Name() string               { return "list_dir" }
func (t *ListDirTool) Description() string        { return "List directory entries honoring .gitignore" }
func (t *ListDirTool) RequiresConfirmation() bool { return false }
func (t *ListDirTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type:        gemini.SchemaObject,
		Description: "Parameters for list_dir",
		Properties: map[string]*gemini.Schema{
			"path": {Type: gemini.SchemaString, Description: "Relative path of the directory (default '.')"},
		},
	}
}

func (t *ListDirTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	var in struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(args, &in)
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
	repoRoot string
	repoSvc  *repository.Service
}

func NewGrep(repoRoot string, repoSvc *repository.Service) *GrepTool {
	return &GrepTool{repoRoot: repoRoot, repoSvc: repoSvc}
}

func (t *GrepTool) Name() string { return "grep" }
func (t *GrepTool) Description() string {
	return "Search text in repository files using regular expressions"
}
func (t *GrepTool) RequiresConfirmation() bool { return false }
func (t *GrepTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type:        gemini.SchemaObject,
		Description: "Parameters for grep",
		Properties: map[string]*gemini.Schema{
			"pattern":          {Type: gemini.SchemaString, Description: "Regular expression pattern to search"},
			"case_insensitive": {Type: gemini.SchemaBoolean, Description: "Case insensitive search"},
		},
		Required: []string{"pattern"},
	}
}

func (t *GrepTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	var in struct {
		Pattern         string `json:"pattern"`
		CaseInsensitive bool   `json:"case_insensitive"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return Result{}, fmt.Errorf("invalid arguments: %w", err)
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
