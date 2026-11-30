package repository_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/repository"
)

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func newRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, ".gitignore", "node_modules/\n*.log\n")
	write(t, root, "main.go", "package main\n")
	write(t, root, "internal/config/config.go", "package config\n")
	write(t, root, "internal/secret.txt", "hello")
	write(t, root, "node_modules/pkg/index.js", "ignored")
	write(t, root, "debug.log", "ignored")
	write(t, root, ".env", "GEMINI_API_KEY=real-secret")
	write(t, root, ".env.example", "GEMINI_API_KEY=")
	write(t, root, ".git/config", "ignored")
	write(t, root, "sub/.gitignore", "generated.txt\n")
	write(t, root, "sub/keep.txt", "keep")
	write(t, root, "sub/generated.txt", "ignored")
	write(t, root, "a/b/c/ok.txt", "ok")
	write(t, root, "a/b/c/d/deep.txt", "too deep")
	return root
}

func contains(entries []repository.TreeEntry, path string) bool {
	for _, entry := range entries {
		if entry.Path == path {
			return true
		}
	}
	return false
}

func TestTreeHonorsGitignoreAndSecrets(t *testing.T) {
	root := newRepo(t)
	svc := repository.NewService(repository.Options{})

	tree, err := svc.Tree(context.Background(), root)

	require.NoError(t, err)
	assert.True(t, contains(tree.Entries, "main.go"))
	assert.True(t, contains(tree.Entries, "internal"))
	assert.True(t, contains(tree.Entries, "internal/config/config.go"))
	assert.True(t, contains(tree.Entries, ".env.example"))
	assert.True(t, contains(tree.Entries, "sub/keep.txt"))
	assert.False(t, contains(tree.Entries, "sub/generated.txt"))
	assert.False(t, contains(tree.Entries, "node_modules"))
	assert.False(t, contains(tree.Entries, "debug.log"))
	assert.False(t, contains(tree.Entries, ".env"))
	assert.False(t, contains(tree.Entries, ".git"))
	assert.False(t, tree.Truncated)

	rendered := tree.String()
	assert.Contains(t, rendered, "internal/config/config.go")
	assert.NotContains(t, rendered, "real-secret")
	assert.True(t, strings.HasSuffix(rendered, "\n"))
}

func TestTreeDepthLimit(t *testing.T) {
	root := newRepo(t)
	svc := repository.NewService(repository.Options{Depth: 3})

	tree, err := svc.Tree(context.Background(), root)

	require.NoError(t, err)
	assert.True(t, contains(tree.Entries, "a/b/c"))
	assert.False(t, contains(tree.Entries, "a/b/c/d"))
	assert.False(t, contains(tree.Entries, "a/b/c/d/deep.txt"))
}

func TestTreeEntryLimit(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt", "d.txt"} {
		write(t, root, name, "x")
	}
	svc := repository.NewService(repository.Options{MaxEntries: 2})

	tree, err := svc.Tree(context.Background(), root)

	require.NoError(t, err)
	assert.Len(t, tree.Entries, 2)
	assert.True(t, tree.Truncated)
}

func TestTreeRejectsInvalidRoot(t *testing.T) {
	svc := repository.NewService(repository.Options{})
	_, err := svc.Tree(context.Background(), filepath.Join(t.TempDir(), "missing"))
	require.ErrorIs(t, err, repository.ErrInvalidRoot)
}

func TestReadFile(t *testing.T) {
	root := newRepo(t)
	svc := repository.NewService(repository.Options{})

	content, err := svc.ReadFile(context.Background(), root, "internal/config/config.go")

	require.NoError(t, err)
	assert.Equal(t, "internal/config/config.go", content.Path)
	assert.Equal(t, "package config\n", content.Content)
	assert.False(t, content.Truncated)
}

func TestReadFileTruncates(t *testing.T) {
	root := t.TempDir()
	write(t, root, "big.txt", strings.Repeat("a", 100))
	svc := repository.NewService(repository.Options{MaxFileBytes: 10})

	content, err := svc.ReadFile(context.Background(), root, "big.txt")

	require.NoError(t, err)
	assert.Len(t, content.Content, 10)
	assert.True(t, content.Truncated)
}

func TestReadFileRejectsSecretsAndBinaries(t *testing.T) {
	root := newRepo(t)
	write(t, root, "binary.bin", "abc\x00def")
	svc := repository.NewService(repository.Options{})

	_, err := svc.ReadFile(context.Background(), root, ".env")
	require.ErrorIs(t, err, repository.ErrSecretFile)

	_, err = svc.ReadFile(context.Background(), root, "binary.bin")
	require.ErrorIs(t, err, repository.ErrBinaryFile)

	_, err = svc.ReadFile(context.Background(), root, "internal")
	require.ErrorIs(t, err, repository.ErrNotRegularFile)

	content, err := svc.ReadFile(context.Background(), root, ".env.example")
	require.NoError(t, err)
	assert.Contains(t, content.Content, "GEMINI_API_KEY")
}

func TestReadFileRejectsTraversalAndSymlinkEscapes(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.txt")
	require.NoError(t, os.WriteFile(outside, []byte("secret"), 0o600))
	write(t, root, "inside.txt", "inside")
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "escape.txt")))
	require.NoError(t, os.Symlink(filepath.Join(root, "inside.txt"), filepath.Join(root, "alias.txt")))
	svc := repository.NewService(repository.Options{})

	_, err := svc.ReadFile(context.Background(), root, "../outside.txt")
	require.ErrorIs(t, err, repository.ErrPathOutsideRoot)

	_, err = svc.ReadFile(context.Background(), root, outside)
	require.ErrorIs(t, err, repository.ErrPathOutsideRoot)

	_, err = svc.ReadFile(context.Background(), root, "escape.txt")
	require.ErrorIs(t, err, repository.ErrPathOutsideRoot)

	_, err = svc.ReadFile(context.Background(), root, "")
	require.ErrorIs(t, err, repository.ErrEmptyPath)

	content, err := svc.ReadFile(context.Background(), root, "alias.txt")
	require.NoError(t, err)
	assert.Equal(t, "inside", content.Content)
}

func TestReadFileHonorsCanceledContext(t *testing.T) {
	root := newRepo(t)
	svc := repository.NewService(repository.Options{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := svc.ReadFile(ctx, root, "main.go")
	require.Error(t, err)

	_, err = svc.Tree(ctx, root)
	require.Error(t, err)
}
