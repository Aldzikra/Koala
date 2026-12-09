package projectscan

import (
	"encoding/json"
	"regexp"
	"strings"
)

func hasFileSuffix(files []string, suffix string) bool {
	for _, file := range files {
		if strings.HasSuffix(file, suffix) {
			return true
		}
	}
	return false
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func addUnique(items *[]string, value string) {
	if !containsString(*items, value) {
		*items = append(*items, value)
	}
}

func cleanVersion(version string) string {
	version = strings.TrimSpace(version)
	version = strings.Trim(version, `"'`)
	version = strings.TrimPrefix(version, "^")
	version = strings.TrimPrefix(version, "~")
	return version
}

func jsonString(raw, key string) string {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return ""
	}
	value, _ := parsed[key].(string)
	return value
}

func stripInlineMarkdown(text string) string {
	text = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`).ReplaceAllString(text, "")
	text = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`).ReplaceAllString(text, "$1")
	text = strings.ReplaceAll(text, "`", "")
	return strings.TrimSpace(text)
}
