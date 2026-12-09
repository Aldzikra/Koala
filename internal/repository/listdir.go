package repository

import (
	"context"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"

	gitignore "github.com/sabhiram/go-gitignore"
)

// ListDir returns the entries of a directory inside the repository sandbox,
// honoring .gitignore and built-in exclusions.
func (s *Service) ListDir(ctx context.Context, root, relPath string) ([]DirEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rootAbs, err := resolveRoot(root)
	if err != nil {
		return nil, err
	}

	target := rootAbs
	rel := "."
	if trimmed := strings.TrimSpace(relPath); trimmed != "" && trimmed != "." && trimmed != "/" {
		rel, target, err = safePath(rootAbs, relPath)
		if err != nil {
			return nil, err
		}
	}

	info, err := os.Stat(target)
	if err != nil {
		return nil, fmt.Errorf("repository: stat %s: %w", rel, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: %s", ErrNotRegularFile, rel)
	}

	rules := loadIgnoreForPath(rootAbs, rel)
	entries, err := os.ReadDir(target)
	if err != nil {
		return nil, fmt.Errorf("repository: read dir %s: %w", rel, err)
	}

	out := make([]DirEntry, 0, len(entries))
	for _, entry := range entries {
		if item, ok := dirEntry(rel, rules, entry); ok {
			out = append(out, item)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func dirEntry(rel string, rules map[string]*gitignore.GitIgnore, entry os.DirEntry) (DirEntry, bool) {
	name := entry.Name()
	childRel := name
	if rel != "." {
		childRel = path.Join(rel, name)
	}
	if builtinExcluded(childRel, entry.IsDir()) || isIgnored(rules, childRel, entry.IsDir()) {
		return DirEntry{}, false
	}
	var size int64
	if !entry.IsDir() {
		if fi, err := entry.Info(); err == nil {
			size = fi.Size()
		}
	}
	return DirEntry{Name: name, IsDir: entry.IsDir(), Size: size}, true
}
