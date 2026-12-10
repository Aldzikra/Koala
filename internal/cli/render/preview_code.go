package render

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/cli/theme"
)

// FilePreview is one computed diff, prepared by the app layer so render stays
// free of filesystem and edit code.
type FilePreview struct {
	Patch string // unified patch, already generated
	Error string // why the preview could not be computed
}

// PreviewLinesWithFiles renders edit_file and apply_changes previews. The app
// supplies one computed patch per path.
func PreviewLinesWithFiles(name string, args json.RawMessage, previews map[string]FilePreview, width int) []string {
	if name != "edit_file" && name != "apply_changes" && name != "docs_generate" {
		return PreviewLines(name, args, "", true, width)
	}
	out := PreviewLines(name, args, "", true, width)
	switch name {
	case "edit_file":
		var in struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(args, &in)
		return append(out, previewBlock(previews[in.Path], width)...)
	case "apply_changes":
		return append(out, changesPreview(args, previews, width)...)
	case "docs_generate":
		var in struct {
			Mode string `json:"mode"`
		}
		_ = json.Unmarshal(args, &in)
		if !strings.EqualFold(strings.TrimSpace(in.Mode), "write") {
			return out
		}
		out = append(out, theme.Styles.ToolDimItalic.Render("documentation-only changes"))
		return append(out, changesPreview(args, previews, width)...)
	}
	return out
}

func changesPreview(args json.RawMessage, previews map[string]FilePreview, width int) []string {
	var in struct {
		Changes []struct {
			Op   string `json:"op"`
			Path string `json:"path"`
			To   string `json:"to"`
		} `json:"changes"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return []string{"", theme.Styles.Honey.Render("! invalid changes: " + err.Error())}
	}
	var out []string
	for _, change := range in.Changes {
		op := strings.ToLower(strings.TrimSpace(change.Op))
		header := fmt.Sprintf("%s %s", op, change.Path)
		if op == "rename" {
			header = fmt.Sprintf("rename %s → %s", change.Path, change.To)
			out = append(out, "", theme.Styles.ToolMetaBold.Render(header))
			continue
		}
		out = append(out, "", theme.Styles.ToolMetaBold.Render(header))
		out = append(out, previewBlock(previews[change.Path], width)...)
	}
	return out
}

func previewBlock(preview FilePreview, width int) []string {
	if preview.Error != "" {
		return []string{theme.Styles.Honey.Render("! " + preview.Error)}
	}
	if preview.Patch == "" {
		return []string{theme.Styles.Fur.Render("(no changes)")}
	}
	return UnifiedDiff(preview.Patch, width)
}
