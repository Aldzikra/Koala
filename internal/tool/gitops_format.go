// gitops_format.go renders stats, categories, flags, and short identifiers.
package tool

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/aldzikra/koala/pkg/git"
)

const (
	largeChangeThreshold = 500
	secretCategory       = "SECRET?"
)

func categoryForPath(p string) string {
	p = path.Clean(strings.TrimSpace(p))
	base := path.Base(p)
	switch {
	case strings.Contains(p, "migrations/") || strings.HasPrefix(p, "migrations/"):
		return "migration"
	case base == "go.mod", base == "go.sum", base == "package.json",
		base == "package-lock.json", base == "yarn.lock", base == "pnpm-lock.yaml",
		base == "Cargo.lock", base == "Cargo.toml", base == "poetry.lock",
		base == "requirements.txt", base == "Pipfile.lock":
		return "deps"
	case strings.HasSuffix(base, "_test.go"), strings.Contains(p, "/test/"),
		strings.Contains(base, ".spec."):
		return "test"
	case strings.HasSuffix(base, ".md"), strings.HasPrefix(p, "docs/"), strings.Contains(p, "/docs/"):
		return "docs"
	case base == "Makefile", strings.HasPrefix(base, "Dockerfile"),
		strings.HasPrefix(p, ".github/"), strings.Contains(p, "/.github/"),
		strings.HasPrefix(base, ".env"), strings.HasSuffix(base, ".yaml"),
		strings.HasSuffix(base, ".yml"), strings.HasSuffix(base, ".toml"):
		return "config"
	default:
		return "code"
	}
}

func statsTable(stats []git.FileStat) string {
	var sb strings.Builder
	for _, stat := range stats {
		_, _ = fmt.Fprintf(&sb, "%s  %s  %s  [%s]\n", stat.Status, statCounts(stat), statPath(stat), categoryForPath(stat.Path))
	}
	return sb.String()
}

func statCounts(stat git.FileStat) string {
	if stat.Binary {
		return "+0 -0"
	}
	return fmt.Sprintf("+%d -%d", stat.Added, stat.Deleted)
}

func statPath(stat git.FileStat) string {
	if stat.OldPath != "" {
		return stat.OldPath + " -> " + stat.Path
	}
	return stat.Path
}

func statFlags(ctx context.Context, client *git.Client, stat git.FileStat, staged bool) []string {
	var flags []string
	category := categoryForPath(stat.Path)
	if category == "migration" {
		flags = append(flags, "RISK:migration")
	}
	if category == "deps" {
		flags = append(flags, "RISK:deps")
	}
	if stat.Added+stat.Deleted > largeChangeThreshold {
		flags = append(flags, "RISK:large")
	}
	if !stat.Binary && stat.Status != "D" {
		if diff, err := client.DiffFile(ctx, stat.Path, staged); err == nil {
			if git.ContainsSecret(git.DiffAddedText(diff)) {
				flags = append(flags, secretCategory)
			}
		}
	}
	return flags
}

func limitLines(text string, limit int) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) > limit {
		return strings.Join(lines[:limit], "\n") + fmt.Sprintf("\n… +%d lines\n", len(lines)-limit)
	}
	return strings.Join(lines, "\n") + "\n"
}

func shortHash(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}
