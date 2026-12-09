package app

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/pkg/git"
)

// PreviewLines reads the current file, then hands the pure rendering to the
// render package. Protected-branch detection for an implicit push branch also
// stays here because it needs the repository.
func (a *App) PreviewLines(ctx context.Context, name string, args json.RawMessage, width int) []string {
	oldContent, oldOK := a.previewData(ctx, name, args)
	lines := render.PreviewLines(name, args, oldContent, oldOK, width)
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
