package repository

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	gitignore "github.com/sabhiram/go-gitignore"
)

// Grep searches repository files for a regular expression, honoring .gitignore
// and skipping binary and secret files.
func (s *Service) Grep(ctx context.Context, root string, opts GrepOptions) (GrepResult, error) {
	if err := ctx.Err(); err != nil {
		return GrepResult{}, err
	}
	re, err := compileGrepPattern(opts)
	if err != nil {
		return GrepResult{}, err
	}

	rootAbs, err := resolveRoot(root)
	if err != nil {
		return GrepResult{}, err
	}

	walker := &grepWalker{
		re:           re,
		maxMatches:   firstPositive(opts.MaxMatches, s.options.MaxMatches),
		maxFileBytes: firstPositive(opts.MaxFileBytes, s.options.MaxFileBytes),
		rules:        make(map[string]*gitignore.GitIgnore),
	}
	walkErr := filepath.WalkDir(rootAbs, func(currentPath string, entry fs.DirEntry, walkErr error) error {
		return walker.visit(ctx, rootAbs, currentPath, entry, walkErr)
	})
	if walkErr != nil {
		return GrepResult{}, fmt.Errorf("repository: grep: %w", walkErr)
	}
	return walker.result, nil
}

func compileGrepPattern(opts GrepOptions) (*regexp.Regexp, error) {
	pattern := strings.TrimSpace(opts.Pattern)
	if pattern == "" {
		return nil, ErrInvalidPattern
	}
	flags := ""
	if opts.CaseInsensitive {
		flags = "i"
	}
	re, err := regexp.Compile("(?" + flags + ")" + pattern)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidPattern, err) //nolint:errorlint // wrapping error
	}
	return re, nil
}

func firstPositive(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

type grepWalker struct {
	re           *regexp.Regexp
	maxMatches   int
	maxFileBytes int
	rules        map[string]*gitignore.GitIgnore
	result       GrepResult
}

func (w *grepWalker) visit(
	ctx context.Context,
	rootAbs, currentPath string,
	entry fs.DirEntry,
	walkErr error,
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
			w.rules[""] = matcher
		}
		return nil
	}
	rel = filepath.ToSlash(rel)

	if entry.IsDir() {
		return w.visitDir(rel, currentPath)
	}
	if builtinExcluded(rel, false) || isIgnored(w.rules, rel, false) {
		return nil
	}
	if len(w.result.Matches) >= w.maxMatches {
		w.result.Truncated = true
		return fs.SkipAll
	}
	return w.searchFile(rel, currentPath)
}

func (w *grepWalker) visitDir(rel, currentPath string) error {
	if builtinExcluded(rel, true) || isIgnored(w.rules, rel, true) {
		return fs.SkipDir
	}
	if matcher := loadIgnore(currentPath); matcher != nil {
		w.rules[rel] = matcher
	}
	return nil
}

func (w *grepWalker) searchFile(rel, currentPath string) error {
	data, err := readFileLimited(currentPath, int64(w.maxFileBytes))
	if err != nil || bytes.IndexByte(data, 0) >= 0 {
		return nil
	}
	for i, line := range strings.Split(string(data), "\n") {
		if !w.re.MatchString(line) {
			continue
		}
		if len(w.result.Matches) >= w.maxMatches {
			w.result.Truncated = true
			return fs.SkipAll
		}
		w.result.Matches = append(w.result.Matches, Match{
			Path: rel,
			Line: i + 1,
			Text: strings.TrimRight(line, "\r"),
		})
	}
	return nil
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
