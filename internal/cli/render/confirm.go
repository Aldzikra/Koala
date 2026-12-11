// confirm.go lists what an approval covers and marks protected branches.
package render

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

var (
	protectedBranches = []string{"main", "master"}
)

// SetProtectedBranches mirrors the git policy into the preview so a push to a
// protected branch is visibly called out before approval.
func SetProtectedBranches(branches []string) {
	if len(branches) == 0 {
		protectedBranches = nil
		return
	}
	protectedBranches = append([]string(nil), branches...)
}

// IsProtectedBranch reports whether name matches a configured protected branch.
func IsProtectedBranch(name string) bool {
	name = strings.TrimSpace(name)
	for _, branch := range protectedBranches {
		if strings.TrimSpace(branch) == name {
			return true
		}
	}
	return false
}

// ConfirmLines lists every tool argument so nothing is approved unseen.
func ConfirmLines(name string, raw json.RawMessage) []string {
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		return []string{Sanitize(string(raw))}
	}
	keys := make([]string, 0, len(args))
	for key := range args {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var lines []string
	for _, key := range keys {
		value := confirmValue(name, key, args[key])
		lines = append(lines, strings.Split(Sanitize(key+": "+value), "\n")...)
	}
	if name == "git_push" {
		if branch, ok := args["branch"].(string); ok && IsProtectedBranch(branch) {
			lines = append(lines, "! protected branch")
		}
	}
	return lines
}

// confirmValue compresses bulky arguments so the approval card stays readable.
func confirmValue(name, key string, value any) string {
	text := fmt.Sprint(value)
	if list, ok := value.([]any); ok {
		parts := make([]string, len(list))
		for i, item := range list {
			parts[i] = fmt.Sprint(item)
		}
		text = strings.Join(parts, ", ")
	}
	switch {
	case (name == "write_file" || name == "readme_generate") && key == "content":
		return fmt.Sprintf("%d lines", strings.Count(strings.TrimSuffix(text, "\n"), "\n")+1)
	case (name == "apply_changes" || name == "docs_generate") && key == "changes":
		if list, ok := value.([]any); ok {
			return fmt.Sprintf("%d operations", len(list))
		}
	case name == "edit_file" && key == "edits":
		if list, ok := value.([]any); ok {
			return fmt.Sprintf("%d replacements", len(list))
		}
	}
	return text
}
