package gitsec

import (
	"context"
	"strconv"
	"strings"

	"github.com/aldzikra/koala/pkg/git"
)

// diffScanner walks unified diff lines and reports the added ones with their
// file and line number.
type diffScanner struct {
	commit string
	file   string
	line   int
	hunk   bool
	added  func(commit, file string, line int, text string)
	newer  func(commit, file string) // a file the commit adds
	isNew  bool
}

func (d *diffScanner) feed(text string) {
	switch {
	case strings.HasPrefix(text, git.HistoryMarker):
		d.commit, d.hunk = strings.TrimPrefix(text, git.HistoryMarker), false
	case strings.HasPrefix(text, "diff --git "):
		d.file, d.hunk, d.isNew = "", false, false
	case strings.HasPrefix(text, "@@ "):
		d.line, d.hunk = hunkStart(text), true
	case !d.hunk:
		d.header(text)
	case strings.HasPrefix(text, "+"):
		d.added(d.commit, d.file, d.line, text[1:])
		d.line++
	}
}

func (d *diffScanner) header(text string) {
	if strings.HasPrefix(text, "new file mode ") {
		d.isNew = true
		return
	}
	name, ok := strings.CutPrefix(text, "+++ ")
	if !ok {
		return
	}
	name = strings.TrimSuffix(name, "\t")
	if unquoted, err := strconv.Unquote(name); err == nil {
		name = unquoted
	}
	d.file = strings.TrimPrefix(name, "b/")
	if d.isNew && d.newer != nil {
		d.newer(d.commit, d.file)
	}
}

// hunkStart reads the new-file start line from "@@ -a,b +c,d @@".
func hunkStart(header string) int {
	_, rest, ok := strings.Cut(header, " +")
	if !ok {
		return 0
	}
	end := strings.IndexAny(rest, ", ")
	if end < 0 {
		return 0
	}
	line, _ := strconv.Atoi(rest[:end])
	return line
}

// ScanDiff reports credentials on the added lines of a unified diff.
func ScanDiff(diff string) []Finding {
	var out []Finding
	scanner := &diffScanner{added: func(_, file string, line int, text string) {
		if secret, ok := git.FindSecret(text); ok {
			out = append(out, Finding{
				Kind: SecretInDiff, Severity: Critical, Path: file, Line: line,
				Detail: "looks like a secret: " + Redact(secret),
				Fix:    "remove it from the branch and rotate the key",
			})
		}
	}}
	for _, line := range strings.Split(diff, "\n") {
		scanner.feed(line)
	}
	return out
}

func (a *auditor) stagedContent(ctx context.Context) error {
	return a.diffContent(ctx, true)
}

func (a *auditor) worktreeContent(ctx context.Context) error {
	return a.diffContent(ctx, false)
}

func (a *auditor) diffContent(ctx context.Context, staged bool) error {
	diff, err := a.client.ContentDiff(ctx, staged)
	if err != nil {
		return err
	}
	scanner := &diffScanner{added: func(_, file string, line int, text string) {
		if secret, ok := git.FindSecret(text); ok {
			a.add(Finding{
				Kind: SecretInStaged, Severity: Critical, Path: file, Line: line,
				Detail: "looks like a secret: " + Redact(secret),
				Fix:    "move the value to an ignored file or the environment, then unstage the old change",
			})
		}
	}}
	for _, line := range strings.Split(diff, "\n") {
		scanner.feed(line)
	}
	return nil
}

// maxHistoryFindings bounds the report of a badly leaking history.
const maxHistoryFindings = 100

func (a *auditor) history(ctx context.Context) error {
	limit := a.opts.HistoryLimit
	if limit <= 0 {
		limit = DefaultHistoryLimit
	}
	seen := make(map[string]bool)
	report := func(key, file string, line int, detail string) {
		if seen[key] || len(seen) >= maxHistoryFindings {
			return
		}
		seen[key] = true
		a.add(Finding{
			Kind: SecretInHistory, Severity: Warning, Path: file, Line: line, Detail: detail,
			Fix: "rotate the key now; rewriting history comes second",
		})
	}
	scanner := &diffScanner{
		added: func(commit, file string, line int, text string) {
			if secret, ok := git.FindSecret(text); ok {
				report(file+"\x00"+secret, file, line, "commit "+commit+" added "+Redact(secret))
			}
		},
		newer: func(commit, file string) {
			if IsSensitive(file, nil) {
				report(file, file, 0, "commit "+commit+" added this secret file")
			}
		},
	}
	return a.client.StreamHistory(ctx, limit, scanner.feed)
}
