// Package editplan applies exact text replacements and renders unified diffs
// without touching the filesystem, so tools and the TUI can preview a change
// before anything is written.
package editplan

import (
	"fmt"
	"strings"
)

// Edit replaces one unique occurrence of Old with New.
type Edit struct {
	Old string `json:"old"`
	New string `json:"new"`
}

// ApplyEdits applies edits in order. Old must occur exactly once at the moment
// the edit runs; the error states how many times it was found otherwise.
func ApplyEdits(content string, edits []Edit) (string, error) {
	if len(edits) == 0 {
		return content, nil
	}
	result := content
	for i, edit := range edits {
		if edit.Old == "" {
			return "", fmt.Errorf("edit %d: old text must not be empty", i+1)
		}
		count := strings.Count(result, edit.Old)
		if count == 0 {
			return "", fmt.Errorf("edit %d: old text not found in the file", i+1)
		}
		if count > 1 {
			return "", fmt.Errorf("edit %d: old text occurs %d times; include more context to make it unique", i+1, count)
		}
		result = strings.Replace(result, edit.Old, edit.New, 1)
	}
	return result, nil
}

// Count reports how many times text occurs in content.
func Count(content, text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(content, text)
}
