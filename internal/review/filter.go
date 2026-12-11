// filter.go decides which files are not worth a line-by-line review, and how
// risky the rest are.
package review

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/aldzikra/koala/internal/codeinspect"
)

const minifiedLine = 1000

var lockfiles = map[string]bool{
	"go.sum": true, "package-lock.json": true, "pnpm-lock.yaml": true, "npm-shrinkwrap.json": true,
}

var generatedHeader = regexp.MustCompile(`(?m)^\W*Code generated .* DO NOT EDIT\.?`)

// skipReason returns why a file is only summarised, or "".
func skipReason(file fileDiff, content string) string {
	base := path.Base(file.path)
	switch {
	case file.binary:
		return "binary"
	case lockfiles[base] || strings.HasSuffix(base, ".lock"):
		return "lockfile"
	case hasDir(file.path, "vendor") || hasDir(file.path, "node_modules"):
		return "vendored"
	case strings.Contains(base, ".min.") || hasLongLine(file):
		return "minified"
	case generatedHeader.MatchString(firstLines(content)) || generatedHunk(file):
		return "generated"
	case len(file.hunks) == 0:
		return "no content change"
	}
	return ""
}

func hasDir(file, dir string) bool {
	return slices.Contains(strings.Split(path.Dir(file), "/"), dir)
}

func hasLongLine(file fileDiff) bool {
	for _, hunk := range file.hunks {
		for _, line := range hunk.Lines {
			if len(line.Text) > minifiedLine {
				return true
			}
		}
	}
	return false
}

func firstLines(content string) string {
	lines := strings.SplitN(content, "\n", 11)
	return strings.Join(lines[:min(len(lines), 10)], "\n")
}

// generatedHunk finds the header in the diff itself, for new files whose
// content could not be read.
func generatedHunk(file fileDiff) bool {
	for _, hunk := range file.hunks {
		for _, line := range hunk.Lines {
			if line.Right >= 1 && line.Right <= 10 && generatedHeader.MatchString(line.Text) {
				return true
			}
		}
	}
	return false
}

var securityPath = regexp.MustCompile(`(?i)(auth|secur|crypt|token|password|secret|permission|guard|session)`)

func isTest(file string) bool {
	base := path.Base(file)
	stem := strings.TrimSuffix(base, path.Ext(base))
	return strings.HasSuffix(stem, "_test") || strings.HasPrefix(base, "test_") ||
		strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec")
}

func isCode(file string) bool { return codeinspect.DetectLanguage(file) != "" }

// untested reports a code file whose package or module has no changed test.
func untested(file string, changed []string) bool {
	if !isCode(file) || isTest(file) {
		return false
	}
	dir := path.Dir(file)
	stem := strings.TrimSuffix(path.Base(file), path.Ext(file))
	return !slices.ContainsFunc(changed, func(other string) bool {
		if !isTest(other) {
			return false
		}
		sameDir := path.Dir(other) == dir || path.Dir(other) == path.Join(dir, "test")
		return sameDir || strings.Contains(path.Base(other), stem)
	})
}

// Risk ranks, riskiest first.
const (
	rankSecurity = iota
	rankMigration
	rankUntested
	rankOther
)

func rank(file string, secret bool, changed []string) int {
	switch {
	case secret || securityPath.MatchString(file):
		return rankSecurity
	case hasDir(file, "migrations") || strings.HasSuffix(file, ".sql"):
		return rankMigration
	case untested(file, changed):
		return rankUntested
	}
	return rankOther
}
