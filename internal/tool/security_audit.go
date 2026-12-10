// security_audit.go runs the repository audit for tools, the CLI, and the TUI,
// and renders findings as text.
package tool

import (
	"context"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/projectscan"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/gitsec"
)

// SecurityConfig narrows the security audit.
type SecurityConfig struct {
	AllowPaths []string
}

// SecurityAudit audits root. A full audit also detects the project's stacks so
// the matching .gitignore entries are expected.
func SecurityAudit(ctx context.Context, root string, repoSvc *repository.Service, opts gitsec.Options) ([]gitsec.Finding, error) {
	client := git.New(root)
	if opts.Scope == gitsec.ScopeFull {
		opts.Stacks = projectStacks(ctx, root, repoSvc, client)
	}
	return gitsec.Audit(ctx, client, opts)
}

func projectStacks(ctx context.Context, root string, repoSvc *repository.Service, client *git.Client) []string {
	facts, err := projectscan.Scan(ctx, newReadmeSource(root, repoSvc, client))
	if err != nil {
		return nil // the common entries are still checked
	}
	stacks := make([]string, 0, len(facts.Languages))
	for _, language := range facts.Languages {
		stacks = append(stacks, language.Language)
	}
	return stacks
}

// FormatFindings renders findings for the terminal and the model. Details are
// already redacted.
func FormatFindings(findings []gitsec.Finding) string {
	if len(findings) == 0 {
		return "security scan: no findings"
	}
	counts := map[gitsec.Severity]int{}
	for _, f := range findings {
		counts[f.Severity]++
	}
	var out strings.Builder
	fmt.Fprintf(&out, "security scan: %d critical · %d warning · %d info\n",
		counts[gitsec.Critical], counts[gitsec.Warning], counts[gitsec.Info])
	for _, f := range findings {
		fmt.Fprintf(&out, "%s  %s  %s: %s\n  fix: %s\n", f.Severity, f.Location(), f.Kind, f.Detail, f.Fix)
	}
	if leaked := leakedPaths(findings); len(leaked) > 0 {
		out.WriteString(manualSteps(leaked))
	}
	return out.String()
}

// leakedPaths are files whose secret may already be outside this machine or
// stays readable in history.
func leakedPaths(findings []gitsec.Finding) []string {
	var paths []string
	seen := map[string]bool{}
	for _, f := range findings {
		leaked := f.Kind == gitsec.SecretInHistory ||
			(f.Kind == gitsec.TrackedSecretFile && strings.Contains(f.Detail, "pushed"))
		if leaked && f.Severity != gitsec.Info && !seen[f.Path] {
			seen[f.Path] = true
			paths = append(paths, f.Path)
		}
	}
	return paths
}

// manualSteps only suggests removing whole files that are secret files; a
// source file with a leaked value must keep its history.
func manualSteps(paths []string) string {
	var files, sources []string
	for _, path := range paths {
		if gitsec.IsSensitive(path, nil) {
			files = append(files, path)
		} else {
			sources = append(sources, path)
		}
	}
	out := "\nmanual steps (Koala never rewrites history):\n" +
		"1. Rotate or revoke the key at its provider NOW. Anything pushed must be treated as public.\n" +
		"2. Optionally purge it from history:\n"
	if len(files) > 0 {
		out += "   git filter-repo --invert-paths --path " + strings.Join(files, " --path ") + "\n"
	}
	if len(sources) > 0 {
		out += "   git filter-repo --replace-text <file listing each leaked value>  (for " + strings.Join(sources, ", ") + ")\n"
	}
	return out + "   Warning: this rewrites every later commit, needs a force push, and every collaborator must clone again.\n"
}
