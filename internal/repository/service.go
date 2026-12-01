package repository

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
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
		name := entry.Name()
		childRel := name
		if rel != "." {
			childRel = path.Join(rel, name)
		}
		if builtinExcluded(childRel, entry.IsDir()) || isIgnored(rules, childRel, entry.IsDir()) {
			continue
		}
		var size int64
		if !entry.IsDir() {
			if fi, infoErr := entry.Info(); infoErr == nil {
				size = fi.Size()
			}
		}
		out = append(out, DirEntry{Name: name, IsDir: entry.IsDir(), Size: size})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// WriteFile writes content to a path inside the repository sandbox, creating
// parent directories as needed.
func (s *Service) WriteFile(ctx context.Context, root, relPath, content string) (WriteResult, error) {
	if err := ctx.Err(); err != nil {
		return WriteResult{}, err
	}

	rootAbs, err := resolveRoot(root)
	if err != nil {
		return WriteResult{}, err
	}
	rel, abs, err := writePath(rootAbs, relPath)
	if err != nil {
		return WriteResult{}, err
	}
	if len(content) > s.options.MaxWriteBytes {
		return WriteResult{}, fmt.Errorf("%w: %d bytes exceeds limit of %d",
			ErrWriteTooLarge, len(content), s.options.MaxWriteBytes)
	}

	if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil { //nolint:gosec // sandboxed write directory
		return WriteResult{}, fmt.Errorf("repository: create dir for %s: %w", rel, err)
	}
	_, statErr := os.Stat(abs)
	created := errors.Is(statErr, os.ErrNotExist)

	if err := os.WriteFile(abs, []byte(content), 0o600); err != nil { //nolint:gosec // sandboxed file write
		return WriteResult{}, fmt.Errorf("repository: write %s: %w", rel, err)
	}
	return WriteResult{Path: rel, Bytes: len(content), Created: created}, nil
}

// Grep searches repository files for a regular expression, honoring .gitignore
// and skipping binary and secret files.
func (s *Service) Grep(ctx context.Context, root string, opts GrepOptions) (GrepResult, error) {
	if err := ctx.Err(); err != nil {
		return GrepResult{}, err
	}
	pattern := strings.TrimSpace(opts.Pattern)
	if pattern == "" {
		return GrepResult{}, ErrInvalidPattern
	}
	flags := ""
	if opts.CaseInsensitive {
		flags = "i"
	}
	re, err := regexp.Compile("(?" + flags + ")" + pattern)
	if err != nil {
		return GrepResult{}, fmt.Errorf("%w: %v", ErrInvalidPattern, err) //nolint:errorlint // wrapping error
	}

	rootAbs, err := resolveRoot(root)
	if err != nil {
		return GrepResult{}, err
	}
	maxMatches := opts.MaxMatches
	if maxMatches <= 0 {
		maxMatches = s.options.MaxMatches
	}
	maxFileBytes := opts.MaxFileBytes
	if maxFileBytes <= 0 {
		maxFileBytes = s.options.MaxFileBytes
	}

	rules := make(map[string]*gitignore.GitIgnore)
	var result GrepResult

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

		if isDir {
			if builtinExcluded(rel, true) || isIgnored(rules, rel, true) {
				return fs.SkipDir
			}
			if matcher := loadIgnore(currentPath); matcher != nil {
				rules[rel] = matcher
			}
			return nil
		}
		if builtinExcluded(rel, false) || isIgnored(rules, rel, false) {
			return nil
		}
		if len(result.Matches) >= maxMatches {
			result.Truncated = true
			return fs.SkipAll
		}

		data, readErr := readFileLimited(currentPath, int64(maxFileBytes))
		if readErr != nil {
			return nil
		}
		if bytes.IndexByte(data, 0) >= 0 {
			return nil
		}
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			if !re.MatchString(line) {
				continue
			}
			if len(result.Matches) >= maxMatches {
				result.Truncated = true
				return fs.SkipAll
			}
			result.Matches = append(result.Matches, Match{
				Path: rel,
				Line: i + 1,
				Text: strings.TrimRight(line, "\r"),
			})
		}
		return nil
	})
	if walkErr != nil {
		return GrepResult{}, fmt.Errorf("repository: grep: %w", walkErr)
	}
	return result, nil
}

func readFileLimited(path string, limit int64) ([]byte, error) {
	//nolint:gosec // path comes from a sandboxed walk rooted at the repo.
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	return io.ReadAll(io.LimitReader(file, limit+1))
}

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

	slashed := filepath.ToSlash(clean)
	for _, part := range strings.Split(slashed, "/") {
		if part == ".git" {
			return "", "", fmt.Errorf("%w: %s", ErrPathOutsideRoot, relPath)
		}
	}
	if isSecretFile(path.Base(slashed)) {
		return "", "", fmt.Errorf("%w: %s", ErrSecretFile, relPath)
	}

	abs = filepath.Join(root, clean)

	// Resolve the deepest existing ancestor to catch symlink escapes before the
	// target itself exists.
	ancestor := abs
	for {
		if _, lerr := os.Lstat(ancestor); lerr == nil {
			break
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			break
		}
		ancestor = parent
	}
	resolved, rerr := filepath.EvalSymlinks(ancestor)
	if rerr != nil {
		return "", "", fmt.Errorf("repository: resolve %s: %w", relPath, rerr)
	}
	relative, err := filepath.Rel(root, resolved)
	if err != nil || filepath.IsAbs(relative) || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("%w: %s", ErrPathOutsideRoot, relPath)
	}
	return slashed, abs, nil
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
