package repository

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	gitignore "github.com/sabhiram/go-gitignore"
)

// Tree returns a gitignore-aware repository tree limited by the configured
// depth and entry count.
func (s *Service) Tree(ctx context.Context, root string) (Tree, error) {
	rootAbs, err := resolveRoot(root)
	if err != nil {
		return Tree{}, err
	}

	rules := make(map[string]*gitignore.GitIgnore)
	var tree Tree
	walkErr := filepath.WalkDir(rootAbs, func(currentPath string, entry fs.DirEntry, walkErr error) error {
		return s.visitTreeEntry(ctx, rootAbs, currentPath, entry, walkErr, rules, &tree)
	})
	if walkErr != nil {
		return Tree{}, fmt.Errorf("repository: build tree: %w", walkErr)
	}
	return tree, nil
}

func (s *Service) visitTreeEntry(
	ctx context.Context,
	rootAbs, currentPath string,
	entry fs.DirEntry,
	walkErr error,
	rules map[string]*gitignore.GitIgnore,
	tree *Tree,
) error {
	if walkErr != nil {
		return walkErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	rel, err := filepath.Rel(rootAbs, currentPath)
	if err != nil {
		return err
	}
	if rel == "." {
		if matcher := loadIgnore(currentPath); matcher != nil {
			rules[""] = matcher
		}
		return nil
	}

	rel = filepath.ToSlash(rel)
	isDir := entry.IsDir()
	if builtinExcluded(rel, isDir) || isIgnored(rules, rel, isDir) {
		return skipEntry(isDir)
	}
	if strings.Count(rel, "/")+1 > s.options.Depth {
		return skipEntry(isDir)
	}
	if len(tree.Entries) >= s.options.MaxEntries {
		tree.Truncated = true
		return fs.SkipAll
	}

	info, err := entry.Info()
	if err != nil {
		return err
	}
	tree.Entries = append(tree.Entries, TreeEntry{Path: rel, IsDir: isDir, Size: info.Size()})

	// Load nested .gitignore rules before walking the directory contents.
	if isDir {
		if matcher := loadIgnore(currentPath); matcher != nil {
			rules[rel] = matcher
		}
	}
	return nil
}

func skipEntry(isDir bool) error {
	if isDir {
		return fs.SkipDir
	}
	return nil
}
