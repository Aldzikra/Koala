package gitsec

import (
	"context"
	"path"
	"strings"

	"github.com/aldzikra/koala/pkg/git"
)

// GitignoreHeader labels the block Koala appends to .gitignore.
const GitignoreHeader = "# Added by koala security_check"

// ignoreEntry is an expected .gitignore line and a path it must cover.
type ignoreEntry struct {
	line  string
	probe string
}

var commonIgnores = []ignoreEntry{
	{".env", ".env"},
	{"*.pem", "koala-probe.pem"},
	{"*.key", "koala-probe.key"},
}

var stackIgnores = map[string][]ignoreEntry{
	"go":     {{"/bin", "bin/koala-probe"}, {"*.test", "koala-probe.test"}, {"coverage.out", "coverage.out"}},
	"node":   {{"node_modules/", "node_modules/koala-probe"}, {".npm", ".npm/koala-probe"}},
	"python": {{"__pycache__/", "__pycache__/koala-probe"}, {".venv/", ".venv/koala-probe"}},
	"rust":   {{"/target", "target/koala-probe"}},
}

// missingIgnores returns the expected .gitignore lines that no rule covers.
func (a *auditor) missingIgnores(ctx context.Context) ([]string, error) {
	entries := append([]ignoreEntry(nil), commonIgnores...)
	for _, stack := range a.opts.Stacks {
		entries = append(entries, stackIgnores[strings.ToLower(stack)]...)
	}
	probes := make([]string, len(entries))
	for i, entry := range entries {
		probes[i] = entry.probe
	}
	ignored, err := a.client.IgnoredPaths(ctx, probes)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, entry := range entries {
		if !ignored[entry.probe] {
			missing = append(missing, entry.line)
		}
	}
	return missing, nil
}

func (a *auditor) gitignore(ctx context.Context) error {
	missing, err := a.missingIgnores(ctx)
	if err != nil || len(missing) == 0 {
		return err
	}
	a.add(Finding{
		Kind: GitignoreMissing, Severity: Warning, Path: ".gitignore",
		Detail: "missing: " + strings.Join(missing, ", "),
		Fix:    "security_check fix_gitignore adds them",
	})
	return nil
}

// IgnorePlan returns the lines to append so that the expected entries and
// every unignored secret file are covered.
func IgnorePlan(ctx context.Context, c *git.Client, opts Options) ([]string, error) {
	opts.Scope, opts.History = ScopeGuard, false
	findings, err := Audit(ctx, c, opts)
	if err != nil {
		return nil, err
	}
	lines, err := (&auditor{client: c, opts: opts}).missingIgnores(ctx)
	if err != nil {
		return nil, err
	}
	for _, f := range findings {
		if f.Kind == UnignoredSecretFile && f.Severity != Info && !covered(f.Path, lines) {
			lines = append(lines, "/"+f.Path)
		}
	}
	return lines, nil
}

func covered(file string, lines []string) bool {
	for _, line := range lines {
		if ok, err := path.Match(line, path.Base(file)); err == nil && ok {
			return true
		}
		if line == "/"+file {
			return true
		}
	}
	return false
}

// AppendIgnores adds lines to a .gitignore body inside Koala's labelled block,
// skipping lines that are already there.
func AppendIgnores(body string, lines []string) string {
	present := make(map[string]bool)
	for _, line := range strings.Split(body, "\n") {
		present[strings.TrimSpace(line)] = true
	}
	var add []string
	for _, line := range lines {
		if !present[line] {
			present[line] = true
			add = append(add, line)
		}
	}
	if len(add) == 0 {
		return body
	}
	block := strings.Join(add, "\n") + "\n"
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	if before, after, ok := strings.Cut(body, GitignoreHeader+"\n"); ok {
		return before + GitignoreHeader + "\n" + block + after
	}
	if body != "" {
		body += "\n"
	}
	return body + GitignoreHeader + "\n" + block
}
