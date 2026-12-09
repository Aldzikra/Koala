package repository

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Service provides repository context reads with a strict sandbox.
type Service struct {
	options Options
}

// NewService constructs a repository context service.
func NewService(options Options) *Service {
	return &Service{options: options.withDefaults()}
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

// WriteFile writes content to a path inside the repository sandbox, creating
// parent directories as needed. The write is atomic: the bytes go to a
// temporary file in the same directory and are renamed over the target, so a
// crash never leaves a half-written source file.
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

	dir := filepath.Dir(abs)
	if err := os.MkdirAll(dir, 0o750); err != nil { //nolint:gosec // sandboxed write directory
		return WriteResult{}, fmt.Errorf("repository: create dir for %s: %w", rel, err)
	}
	_, statErr := os.Stat(abs)
	created := errors.Is(statErr, os.ErrNotExist)

	temp, err := os.CreateTemp(dir, ".koala-write-*")
	if err != nil {
		return WriteResult{}, fmt.Errorf("repository: create temp for %s: %w", rel, err)
	}
	tempName := temp.Name()
	defer func() { _ = os.Remove(tempName) }()

	if _, err := temp.WriteString(content); err != nil {
		_ = temp.Close()
		return WriteResult{}, fmt.Errorf("repository: write %s: %w", rel, err)
	}
	if err := temp.Close(); err != nil {
		return WriteResult{}, fmt.Errorf("repository: close %s: %w", rel, err)
	}
	if err := os.Rename(tempName, abs); err != nil {
		return WriteResult{}, fmt.Errorf("repository: replace %s: %w", rel, err)
	}
	return WriteResult{Path: rel, Bytes: len(content), Created: created}, nil
}

// DeleteFile removes one file inside the sandbox. Directories are rejected so
// a broad path cannot erase a subtree.
func (s *Service) DeleteFile(ctx context.Context, root, relPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	rootAbs, err := resolveRoot(root)
	if err != nil {
		return err
	}
	rel, abs, err := writePath(rootAbs, relPath)
	if err != nil {
		return err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return fmt.Errorf("repository: stat %s: %w", rel, err)
	}
	if info.IsDir() {
		return fmt.Errorf("%w: %s", ErrNotRegularFile, rel)
	}
	if err := os.Remove(abs); err != nil {
		return fmt.Errorf("repository: delete %s: %w", rel, err)
	}
	return nil
}

// ResolveWrite validates a path that is about to be written and returns its
// repository-relative form. Callers use it to reject a whole transaction before
// touching any file.
func (s *Service) ResolveWrite(root, relPath string) (string, error) {
	rootAbs, err := resolveRoot(root)
	if err != nil {
		return "", err
	}
	rel, _, err := writePath(rootAbs, relPath)
	if err != nil {
		return "", err
	}
	return rel, nil
}
