package repository

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	gitignore "github.com/sabhiram/go-gitignore"
)

// Service provides repository context reads with a strict sandbox.
type Service struct {
	options Options
}

// NewService constructs a repository context service.
func NewService(options Options) *Service {
	return &Service{options: options.withDefaults()}
}

// Tree returns a gitignore-aware repository tree limited by the configured
// depth and entry count.
func (s *Service) Tree(ctx context.Context, root string) (Tree, error) {
	rootAbs, err := resolveRoot(root)
	if err != nil {
		return Tree{}, err
	}

	rules := make(map[string]*gitignore.GitIgnore)
	var tree Tree

	walkErr := filepath.WalkDir(rootAbs, func(currentPath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}

		rel, relErr := filepath.Rel(rootAbs, currentPath)
		if relErr != nil {
			return relErr
		}
		if rel == "." {
			if matcher := loadIgnore(currentPath); matcher != nil {
				rules[""] = matcher
			}
			return nil
		}

		rel = filepath.ToSlash(rel)
		isDir := entry.IsDir()

		if builtinExcluded(rel, isDir) {
			if isDir {
				return fs.SkipDir
			}
			return nil
		}
		if isIgnored(rules, rel, isDir) {
			if isDir {
				return fs.SkipDir
			}
			return nil
		}

		depth := strings.Count(rel, "/") + 1
		if depth > s.options.Depth {
			if isDir {
				return fs.SkipDir
			}
			return nil
		}
		if len(tree.Entries) >= s.options.MaxEntries {
			tree.Truncated = true
			return fs.SkipAll
		}

		info, infoErr := entry.Info()
		if infoErr != nil {
			return infoErr
		}
		tree.Entries = append(tree.Entries, TreeEntry{
			Path:  rel,
			IsDir: isDir,
			Size:  info.Size(),
		})

		// Load nested .gitignore rules before walking the directory contents.
		if isDir {
			if matcher := loadIgnore(currentPath); matcher != nil {
				rules[rel] = matcher
			}
		}
		return nil
	})
	if walkErr != nil {
		return Tree{}, fmt.Errorf("repository: build tree: %w", walkErr)
	}
	return tree, nil
}

// ReadFile returns a sandboxed, size-limited text file.
func (s *Service) ReadFile(ctx context.Context, root, relPath string) (FileContent, error) {
	if err := ctx.Err(); err != nil {
		return FileContent{}, err
	}
	rootAbs, err := resolveRoot(root)
	if err != nil {
		return FileContent{}, err
	}
	rel, abs, err := safePath(rootAbs, relPath)
	if err != nil {
		return FileContent{}, err
	}

	info, err := os.Stat(abs)
	if err != nil {
		return FileContent{}, fmt.Errorf("repository: stat %s: %w", rel, err)
	}
	if !info.Mode().IsRegular() {
		return FileContent{}, fmt.Errorf("%w: %s", ErrNotRegularFile, rel)
	}

	//nolint:gosec // abs was resolved and sandboxed by safePath.
	file, err := os.Open(abs)
	if err != nil {
		return FileContent{}, fmt.Errorf("repository: open %s: %w", rel, err)
	}
	defer func() { _ = file.Close() }()

	limit := int64(s.options.MaxFileBytes)
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return FileContent{}, fmt.Errorf("repository: read %s: %w", rel, err)
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return FileContent{}, fmt.Errorf("%w: %s", ErrBinaryFile, rel)
	}

	truncated := int64(len(data)) > limit
	if truncated {
		data = data[:limit]
	}
	return FileContent{
		Path:      rel,
		Content:   string(data),
		Truncated: truncated,
	}, nil
}

func resolveRoot(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		root = "."
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidRoot, err)
	}
	abs = filepath.Clean(abs)

	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidRoot, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: %s", ErrInvalidRoot, abs)
	}
	return abs, nil
}

func safePath(root, relPath string) (rel, abs string, err error) {
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return "", "", ErrEmptyPath
	}
	native := filepath.FromSlash(relPath)
	if filepath.IsAbs(native) {
		return "", "", fmt.Errorf("%w: %s", ErrPathOutsideRoot, relPath)
	}

	clean := filepath.Clean(native)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("%w: %s", ErrPathOutsideRoot, relPath)
	}

	resolved, err := filepath.EvalSymlinks(filepath.Join(root, clean))
	if err != nil {
		return "", "", fmt.Errorf("repository: resolve %s: %w", relPath, err)
	}
	relative, err := filepath.Rel(root, resolved)
	if err != nil || filepath.IsAbs(relative) || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("%w: %s", ErrPathOutsideRoot, relPath)
	}

	relative = filepath.ToSlash(relative)
	for _, part := range strings.Split(relative, "/") {
		if part == ".git" {
			return "", "", fmt.Errorf("%w: %s", ErrPathOutsideRoot, relPath)
		}
	}
	if isSecretFile(path.Base(relative)) {
		return "", "", fmt.Errorf("%w: %s", ErrSecretFile, relPath)
	}
	return relative, resolved, nil
}

func loadIgnore(dir string) *gitignore.GitIgnore {
	matcher, err := gitignore.CompileIgnoreFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		return nil
	}
	return matcher
}

func isIgnored(rules map[string]*gitignore.GitIgnore, rel string, isDir bool) bool {
	dir := ""
	if idx := strings.LastIndex(rel, "/"); idx >= 0 {
		dir = rel[:idx]
	}
	for {
		if matcher, ok := rules[dir]; ok {
			candidate := rel
			if dir != "" {
				candidate = strings.TrimPrefix(rel, dir+"/")
			}
			if matcher.MatchesPath(candidate) {
				return true
			}
			if isDir && matcher.MatchesPath(candidate+"/") {
				return true
			}
		}
		if dir == "" {
			return false
		}
		if idx := strings.LastIndex(dir, "/"); idx >= 0 {
			dir = dir[:idx]
		} else {
			dir = ""
		}
	}
}

func builtinExcluded(rel string, isDir bool) bool {
	base := path.Base(rel)
	if base == ".git" || base == ".koala" {
		return true
	}
	if isDir {
		return false
	}
	return isSecretFile(base) || base == ".DS_Store" || base == "Thumbs.db"
}

func isSecretFile(name string) bool {
	if name == ".env.example" {
		return false
	}
	if name == ".env" || strings.HasPrefix(name, ".env.") {
		return true
	}
	switch name {
	case ".netrc", "id_rsa", "id_ed25519", "id_ecdsa":
		return true
	}
	return strings.HasSuffix(name, ".pem") || strings.HasSuffix(name, ".key")
}
