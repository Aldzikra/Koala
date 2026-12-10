package gitsec

import (
	"path"
	"regexp"
	"strings"
)

// sensitiveFile describes one kind of file that normally holds secrets.
type sensitiveFile struct {
	pattern string
	// suffix matches the whole path tail instead of the base name.
	suffix bool
	// content, when set, must match for the file to count.
	content *regexp.Regexp
}

var registryToken = regexp.MustCompile(`(?im)(_authToken|_auth|_password|password)\s*[:=]\s*[^$\s]\S*`)

// sensitiveFiles is the table of risky file names; add rows to extend it.
var sensitiveFiles = []sensitiveFile{
	{pattern: ".env"},
	{pattern: ".env.*"},
	{pattern: "*.pem"},
	{pattern: "*.key"},
	{pattern: "*.p12"},
	{pattern: "*.pfx"},
	{pattern: "id_rsa*"},
	{pattern: "id_ed25519*"},
	{pattern: "*.keystore"},
	{pattern: "credentials.json"},
	{pattern: "service-account*.json"},
	{pattern: "*.tfstate"},
	{pattern: "*.tfstate.*"},
	{pattern: ".aws/credentials", suffix: true},
	{pattern: ".npmrc", content: registryToken},
	{pattern: ".pypirc", content: registryToken},
}

// publicSuffixes mark templates and public halves that are safe to commit.
var publicSuffixes = []string{".example", ".sample", ".template", ".dist", ".pub"}

// IsSensitive reports whether a repository path is a secret file. read supplies
// the content for rules that depend on it and may be nil.
func IsSensitive(file string, read func(string) (string, bool)) bool {
	base := path.Base(file)
	for _, suffix := range publicSuffixes {
		if strings.HasSuffix(base, suffix) {
			return false
		}
	}
	for _, rule := range sensitiveFiles {
		if !rule.matches(file, base) {
			continue
		}
		if rule.content == nil {
			return true
		}
		if read == nil {
			return false
		}
		body, ok := read(file)
		return ok && rule.content.MatchString(body)
	}
	return false
}

func (r sensitiveFile) matches(file, base string) bool {
	if r.suffix {
		return file == r.pattern || strings.HasSuffix(file, "/"+r.pattern)
	}
	ok, err := path.Match(r.pattern, base)
	return err == nil && ok
}

// Allowed reports whether allow lists file.
func Allowed(file string, allow []string) bool {
	for _, entry := range allow {
		entry = strings.TrimPrefix(strings.TrimSpace(entry), "./")
		if entry == "" {
			continue
		}
		if entry == file || (strings.HasSuffix(entry, "/") && strings.HasPrefix(file, entry)) {
			return true
		}
		if ok, err := path.Match(entry, file); err == nil && ok {
			return true
		}
	}
	return false
}

// Redact keeps the first four characters of a secret, enough to recognise it.
func Redact(secret string) string {
	runes := []rune(secret)
	if len(runes) <= 4 {
		return "…"
	}
	return string(runes[:4]) + "…"
}
