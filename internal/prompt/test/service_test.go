package prompt_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/prompt"
)

func TestRenderEmbeddedDefault(t *testing.T) {
	svc, err := prompt.NewService("")
	require.NoError(t, err)

	out, err := svc.Render(context.Background(), prompt.Data{
		RepoName: "koala",
		Date:     "2026-11-30",
		Tree:     "cmd/\ninternal/",
		Files: []prompt.File{
			{Path: "main.go", Content: "package main"},
			{Path: "big.go", Content: "partial", Truncated: true},
		},
	})

	require.NoError(t, err)
	assert.Contains(t, out, "Repository: koala")
	assert.Contains(t, out, "Date: 2026-11-30")
	assert.Contains(t, out, "cmd/")
	assert.Contains(t, out, "--- main.go ---")
	assert.Contains(t, out, "package main")
	assert.Contains(t, out, "--- big.go (truncated) ---")
	assert.Contains(t, out, "ʕ•ᴥ•ʔ")
}

func TestRenderWithoutContext(t *testing.T) {
	svc, err := prompt.NewService("")
	require.NoError(t, err)

	out, err := svc.Render(context.Background(), prompt.Data{RepoName: "repo"})

	require.NoError(t, err)
	assert.NotContains(t, out, "Repository tree")
	assert.NotContains(t, out, "Files requested")
}

func TestCustomTemplateDirectory(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(dir, prompt.DefaultTemplateName),
		[]byte("custom {{.RepoName}} {{.Date}}"),
		0o600,
	))

	svc, err := prompt.NewService(dir)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, prompt.DefaultTemplateName), svc.Source())

	out, err := svc.Render(context.Background(), prompt.Data{RepoName: "repo", Date: "today"})
	require.NoError(t, err)
	assert.Equal(t, "custom repo today\n", out)
}

func TestMissingCustomTemplate(t *testing.T) {
	_, err := prompt.NewService(t.TempDir())
	require.Error(t, err)
}

func TestEmptyTemplateRejected(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(dir, prompt.DefaultTemplateName),
		[]byte("   \n"),
		0o600,
	))

	_, err := prompt.NewService(dir)
	require.Error(t, err)
}

func TestInvalidTemplateRejected(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(dir, prompt.DefaultTemplateName),
		[]byte("{{.Broken"),
		0o600,
	))

	_, err := prompt.NewService(dir)
	require.Error(t, err)
}

func TestRenderHonorsCanceledContext(t *testing.T) {
	svc, err := prompt.NewService("")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err = svc.Render(ctx, prompt.Data{RepoName: "repo"})
	require.Error(t, err)
}

func TestNilService(t *testing.T) {
	var svc *prompt.Service
	assert.Empty(t, svc.Source())
	_, err := svc.Render(context.Background(), prompt.Data{})
	require.Error(t, err)
}
