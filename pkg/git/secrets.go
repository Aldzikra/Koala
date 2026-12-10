package git

import (
	"regexp"
	"strings"
)

// tokenPatterns match credentials by their shape alone.
var tokenPatterns = []*regexp.Regexp{
	regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
	regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`AIza[0-9A-Za-z_-]{35}`),
	regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{36,}`),
	regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`),
	regexp.MustCompile(`sk_live_[A-Za-z0-9]{16,}`),
	regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`),
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`),
}

// urlSecretPattern captures the password of a scheme://user:pw@ URL.
var urlSecretPattern = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^/\s:@'"]*:([^/\s:@'"]{3,})@`)

// secretPatterns drive redaction, which errs on the side of hiding too much.
var secretPatterns = append(append([]*regexp.Regexp(nil), tokenPatterns...),
	urlSecretPattern,
	regexp.MustCompile(`(?i)(api_key|secret|password|token)\s*[:=]\s*\S{8,}`),
)

// assignedSecretPattern is the strict form of the generic rule: a quoted
// literal, or a bare value that ends the line. Code such as
// "token := client.Token()" must not block a commit.
var assignedSecretPattern = regexp.MustCompile(`(?i)(?:api_key|secret|password|passwd|token)["']?\s*(?::=|[:=])\s*(?:"([^"\\\s]{8,})"|'([^'\\\s]{8,})'|([A-Za-z0-9+/_-]{8,})\s*$)`)

// FindSecret returns the first likely credential on one line. It is stricter
// than ContainsSecret, so it can be used to block an operation.
func FindSecret(line string) (string, bool) {
	for _, pattern := range tokenPatterns {
		if match := pattern.FindString(line); match != "" {
			return match, true
		}
	}
	if match := urlSecretPattern.FindStringSubmatch(line); match != nil && !placeholder(match[1]) {
		return match[1], true
	}
	if match := assignedSecretPattern.FindStringSubmatch(line); match != nil {
		if quoted := match[1] + match[2]; quoted != "" && !placeholder(quoted) {
			return quoted, true
		}
		// A bare word without digits is almost always an identifier.
		if strings.ContainsAny(match[3], "0123456789") {
			return match[3], true
		}
	}
	return "", false
}

func placeholder(value string) bool {
	return strings.Contains(value, "${") || strings.Contains(value, "{{") ||
		strings.HasPrefix(value, "<") || strings.HasPrefix(value, "$") ||
		strings.Trim(value, "*x.") == "" || strings.EqualFold(value, "[REDACTED]")
}

// ContainsSecret reports whether text contains a well-known credential shape.
func ContainsSecret(text string) bool {
	for _, pattern := range secretPatterns {
		if pattern.MatchString(text) {
			return true
		}
	}
	return false
}

// RedactSecrets masks well-known credential shapes so they never leave the
// repository, for example in a diff shown to the model.
func RedactSecrets(text string) string {
	for _, pattern := range secretPatterns {
		text = pattern.ReplaceAllString(text, "[REDACTED]")
	}
	return text
}

// DiffAddedText returns only the added lines of a unified diff, excluding the
// file header, so secret detection cannot be fooled by removed content.
func DiffAddedText(diff string) string {
	var sb strings.Builder
	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			sb.WriteString(strings.TrimPrefix(line, "+"))
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

// MaskSecrets replaces what FindSecret recognises, and whole private key
// blocks, so a diff can be shown without leaking them. Unlike RedactSecrets it
// leaves ordinary code readable.
func MaskSecrets(text string) string {
	lines := strings.Split(text, "\n")
	inKey := false
	for i, line := range lines {
		begins := strings.Contains(line, "-----BEGIN ") && strings.Contains(line, "PRIVATE KEY-----")
		if inKey || begins {
			inKey = !strings.Contains(line, "-----END ")
			lines[i] = line[:min(len(line), 1)] + "[REDACTED]"
			continue
		}
		for range 8 { // more than one credential can share a line
			secret, ok := FindSecret(lines[i])
			if !ok {
				break
			}
			lines[i] = strings.ReplaceAll(lines[i], secret, "[REDACTED]")
		}
	}
	return strings.Join(lines, "\n")
}
