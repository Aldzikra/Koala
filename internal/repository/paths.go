package repository

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	gitignore "github.com/sabhiram/go-gitignore"
)

// loadIgnoreForPath loads .gitignore rules from the repository root down to
// the directory rel (slash-separated, "." for the root).
func loadIgnoreForPath(rootAbs, rel string) map[string]*gitignore.GitIgnore {
	rules := make(map[string]*gitignore.GitIgnore)
	if matcher := loadIgnore(rootAbs); matcher != nil {
		rules[""] = matcher
	}
	if rel == "." || rel == "" {
		return rules
	}
	dir := ""
	for _, part := range strings.Split(rel, "/") {
		dir = path.Join(dir, part)
		if matcher := loadIgnore(filepath.Join(rootAbs, filepath.FromSlash(dir))); matcher != nil {
			rules[dir] = matcher
		}
	}
	return rules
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

// writePath resolves a write target inside the sandbox. Unlike safePath it
// tolerates paths that do not exist yet while still rejecting traversal,
// symlink escapes, .git, and secret files.
func writePath(root, relPath string) (rel, abs string, err error) {
	clean, err := cleanWritePath(relPath)
	if err != nil {
		return "", "", err
	}

	abs = filepath.Join(root, clean)

	// Resolve the deepest existing ancestor to catch symlink escapes before the
	// target itself exists.
	resolved, err := filepath.EvalSymlinks(existingAncestor(abs))
	if err != nil {
		return "", "", fmt.Errorf("repository: resolve %s: %w", relPath, err)
	}
	if err := ensureInsideRoot(root, resolved, relPath); err != nil {
		return "", "", err
	}
	return filepath.ToSlash(clean), abs, nil
}

func cleanWritePath(relPath string) (string, error) {
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return "", ErrEmptyPath
	}
	native := filepath.FromSlash(relPath)
	if filepath.IsAbs(native) {
		return "", fmt.Errorf("%w: %s", ErrPathOutsideRoot, relPath)
	}

	clean := filepath.Clean(native)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %s", ErrPathOutsideRoot, relPath)
	}

	slashed := filepath.ToSlash(clean)
	for _, part := range strings.Split(slashed, "/") {
		if part == ".git" {
			return "", fmt.Errorf("%w: %s", ErrPathOutsideRoot, relPath)
		}
	}
	if isSecretFile(path.Base(slashed)) {
		return "", fmt.Errorf("%w: %s", ErrSecretFile, relPath)
	}
	return clean, nil
}

// existingAncestor walks up from target until it finds a path that exists.
func existingAncestor(target string) string {
	for {
		if _, err := os.Lstat(target); err == nil {
			return target
		}
		parent := filepath.Dir(target)
		if parent == target {
			return target
		}
		target = parent
	}
}

func ensureInsideRoot(root, resolved, relPath string) error {
	relative, err := filepath.Rel(root, resolved)
	if err != nil || filepath.IsAbs(relative) || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%w: %s", ErrPathOutsideRoot, relPath)
	}
	return nil
}

func loadIgnore(dir string) *gitignore.GitIgnore {
	matcher, err := gitignore.CompileIgnoreFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		return nil
	}
	return matcher
}

// Ignored reports whether a repository-relative path is excluded by the
// built-in rules or by any .gitignore that applies to it. The root is expected
// to be absolute, as returned by the CLI's repository resolver.
func (s *Service) Ignored(root, rel string, isDir bool) bool {
	rel = strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(rel)), "./")
	if rel == "" || rel == "." {
		return false
	}
	if builtinExcluded(rel, isDir) {
		return true
	}
	dir := path.Dir(rel)
	if dir == "." {
		dir = ""
	}
	return isIgnored(loadIgnoreForPath(root, dir), rel, isDir)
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
