package projectscan

import (
	"regexp"
	"strings"

	"github.com/aldzikra/koala/pkg/git"
)

var secretNamePattern = regexp.MustCompile(`(?i)(secret|token|password|passwd|api[_-]?key|private[_-]?key|credential)`)

func parseEnvExample(content string) []EnvVar {
	var vars []EnvVar
	comment := ""
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
			comment = ""
		case strings.HasPrefix(trimmed, "#"):
			comment = strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
		default:
			trimmed = strings.TrimPrefix(trimmed, "export ")
			key, value, ok := strings.Cut(trimmed, "=")
			if !ok {
				continue
			}
			key = strings.TrimSpace(key)
			value = strings.Trim(strings.TrimSpace(value), `"'`)
			if key == "" || strings.ContainsAny(key, " \t") {
				continue
			}
			if secretNamePattern.MatchString(key) || git.ContainsSecret(value) {
				value = "[REDACTED]"
			}
			vars = append(vars, EnvVar{Name: key, Example: value, Description: comment})
			comment = ""
		}
	}
	return vars
}
