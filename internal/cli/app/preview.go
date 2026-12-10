package app

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/internal/editplan"
	"github.com/aldzikra/koala/pkg/git"
)

// PreviewLines reads the current file, then hands the pure rendering to the
// render package. Protected-branch detection for an implicit push branch also
// stays here because it needs the repository.
func (a *App) PreviewLines(ctx context.Context, name string, args json.RawMessage, width int) []string {
	var lines []string
	if name == "edit_file" || name == "apply_changes" || name == "docs_generate" {
		lines = render.PreviewLinesWithFiles(name, args, a.previewFiles(ctx, name, args), width)
	} else {
		oldContent, oldOK := a.previewData(ctx, name, args)
		lines = render.PreviewLines(name, args, oldContent, oldOK, width)
	}
	lines = append(lines, a.toolPreview(ctx, name, args, width)...)
	if name == "git_push" {
		var in struct {
			Branch string `json:"branch"`
		}
		_ = json.Unmarshal(args, &in)
		branch := strings.TrimSpace(in.Branch)
		if branch == "" {
			if current, err := git.New(a.RepoRoot).CurrentBranch(ctx); err == nil {
				branch = current
			}
		}
		if branch != "" && render.IsProtectedBranch(branch) && !strings.Contains(strings.Join(lines, "\n"), "! protected branch") {
			lines = append(lines, theme.Styles.Honey.Render("! protected branch"))
		}
	}
	return lines
}

// RenderPreview draws the permission preview body with its gutter.
func (a *App) RenderPreview(ctx context.Context, name string, args json.RawMessage, width int) string {
	body := strings.Join(a.PreviewLines(ctx, name, args, max(width-6, 20)), "\n")
	return "  " + theme.Styles.Fur.Render("│ ") + strings.ReplaceAll(body, "\n", "\n  "+theme.Styles.Fur.Render("│ "))
}

// previewFiles computes one unified patch per file a transactional preview
// will touch. Reading and diffing stay in the app layer; render only styles.
func (a *App) previewFiles(ctx context.Context, name string, args json.RawMessage) map[string]render.FilePreview {
	previews := make(map[string]render.FilePreview)
	switch name {
	case "edit_file":
		var in struct {
			Path    string          `json:"path"`
			Content string          `json:"content"`
			Create  bool            `json:"create"`
			Edits   []editplan.Edit `json:"edits"`
		}
		_ = json.Unmarshal(args, &in)
		previews[in.Path] = a.editPreview(ctx, in.Path, in.Create, in.Content, in.Edits)
	case "apply_changes", "docs_generate":
		var in struct {
			Changes []struct {
				Op      string          `json:"op"`
				Path    string          `json:"path"`
				To      string          `json:"to"`
				Content string          `json:"content"`
				Edits   []editplan.Edit `json:"edits"`
			} `json:"changes"`
		}
		_ = json.Unmarshal(args, &in)
		for _, change := range in.Changes {
			previews[change.Path] = a.changePreview(ctx, change.Op, change.Path, change.Content, change.Edits)
		}
	}
	return previews
}

func (a *App) editPreview(ctx context.Context, path string, create bool, content string, edits []editplan.Edit) render.FilePreview {
	before, ok := a.readPreviewFile(ctx, path)
	if create {
		return render.FilePreview{Patch: editplan.Unified(path, "", content)}
	}
	if !ok {
		return render.FilePreview{Error: "current file could not be read"}
	}
	after, err := editplan.ApplyEdits(before, edits)
	if err != nil {
		return render.FilePreview{Error: err.Error()}
	}
	return render.FilePreview{Patch: editplan.Unified(path, before, after)}
}

func (a *App) changePreview(ctx context.Context, op, path, content string, edits []editplan.Edit) render.FilePreview {
	op = strings.ToLower(strings.TrimSpace(op))
	if op == "rename" {
		return render.FilePreview{}
	}
	before, ok := a.readPreviewFile(ctx, path)
	if op == "create" {
		return render.FilePreview{Patch: editplan.Unified(path, "", content)}
	}
	if !ok {
		return render.FilePreview{Error: "current file could not be read"}
	}
	if op == "delete" {
		return render.FilePreview{Patch: editplan.Unified(path, before, "")}
	}
	after, err := editplan.ApplyEdits(before, edits)
	if err != nil {
		return render.FilePreview{Error: err.Error()}
	}
	return render.FilePreview{Patch: editplan.Unified(path, before, after)}
}

func (a *App) readPreviewFile(ctx context.Context, path string) (string, bool) {
	file, err := a.Repo.ReadFile(ctx, a.RepoRoot, path)
	if err != nil || file.Truncated {
		return "", false
	}
	return file.Content, true
}

// previewData reads the old file body for write previews and the patch for
// staging previews.
func (a *App) previewData(ctx context.Context, name string, args json.RawMessage) (string, bool) {
	var oldContent string
	oldOK := true
	switch name {
	case "write_file":
		var in struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(args, &in)
		old, err := a.Repo.ReadFile(ctx, a.RepoRoot, in.Path)
		oldContent, oldOK = old.Content, err == nil && !old.Truncated
		if !oldOK {
			oldContent = ""
		}
	case "readme_generate":
		var in struct {
			Mode       string `json:"mode"`
			OutputPath string `json:"output_path"`
		}
		_ = json.Unmarshal(args, &in)
		if in.Mode == "write" {
			outputPath := strings.TrimSpace(in.OutputPath)
			if outputPath == "" {
				outputPath = "README.md"
			}
			old, err := a.Repo.ReadFile(ctx, a.RepoRoot, outputPath)
			oldContent, oldOK = old.Content, err == nil && !old.Truncated
			if !oldOK {
				oldContent = ""
			}
		}
	case "stage_hunks", "unstage":
		oldContent = a.previewPatch(ctx, name, args)
	}
	return oldContent, oldOK
}

// previewPatch fetches the hunks a staging action would move.
func (a *App) previewPatch(ctx context.Context, name string, args json.RawMessage) string {
	var in struct {
		Path        string `json:"path"`
		HunkIndexes []int  `json:"hunk_indexes"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return ""
	}
	path := strings.TrimSpace(in.Path)
	if path == "" {
		return ""
	}
	staged := name == "unstage"
	client := git.New(a.RepoRoot)
	if len(in.HunkIndexes) == 0 {
		patch, err := client.DiffFile(ctx, path, staged)
		if err != nil {
			return ""
		}
		return patch
	}
	hunks, err := client.Hunks(ctx, path, staged)
	if err != nil {
		return ""
	}
	selected := make(map[int]bool, len(in.HunkIndexes))
	for _, index := range in.HunkIndexes {
		selected[index] = true
	}
	var sb strings.Builder
	for _, hunk := range hunks {
		if selected[hunk.Index] {
			sb.WriteString(hunk.Patch)
		}
	}
	return sb.String()
}
