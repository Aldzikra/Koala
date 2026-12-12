package git_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/git"
)

func TestResetValidatesModeTargetAndPaths(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()
	head, err := client.ResolveRef(ctx, "HEAD")
	require.NoError(t, err)

	require.ErrorIs(t, client.Reset(ctx, "merge", head, nil), git.ErrForbidden)
	require.ErrorIs(t, client.Reset(ctx, "soft", "-q", nil), git.ErrForbidden)
	require.ErrorIs(t, client.Reset(ctx, "soft", "HEAD~1", nil), git.ErrForbidden)
	require.ErrorIs(t, client.Reset(ctx, "hard", "", []string{"../escape"}), git.ErrForbidden)
	require.ErrorIs(t, client.Reset(ctx, "soft", head, []string{"README.md"}), git.ErrForbidden)

	writeFile(t, dir, "README.md", "# staged")
	runGit(t, dir, "add", "README.md")
	require.NoError(t, client.Reset(ctx, "", "", []string{"README.md"}))
	status, err := client.Status(ctx)
	require.NoError(t, err)
	assert.Contains(t, status, "M README.md")

	branch, err := client.CurrentBranch(ctx)
	require.NoError(t, err)
	assert.Equal(t, "main", branch)
	assert.Equal(t, head, mustResolve(t, client, "HEAD"))
}

func TestResetSoftAndHardMoveHead(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()
	base := mustResolve(t, client, "HEAD")

	writeFile(t, dir, "two.txt", "two")
	commitAll(t, dir, "second")
	writeFile(t, dir, "two.txt", "local")
	require.NoError(t, client.Reset(ctx, "hard", base, nil))
	assert.Equal(t, base, mustResolve(t, client, "HEAD"))
	status, err := client.Status(ctx)
	require.NoError(t, err)
	assert.Empty(t, status)

	writeFile(t, dir, "two.txt", "two")
	commitAll(t, dir, "second again")
	require.NoError(t, client.Reset(ctx, "soft", base, nil))
	assert.Equal(t, base, mustResolve(t, client, "HEAD"))
	status, err = client.Status(ctx)
	require.NoError(t, err)
	assert.Contains(t, status, "A  two.txt")
}

func TestStashCreateDoesNotTouchWorktree(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()
	writeFile(t, dir, "README.md", "# local")
	stash, err := client.StashCreate(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, stash)
	status, err := client.Status(ctx)
	require.NoError(t, err)
	assert.Contains(t, status, "M README.md")

	require.NoError(t, client.Reset(ctx, "hard", mustResolve(t, client, "HEAD"), nil))
	sha, err := client.ResolveRef(ctx, stash)
	require.NoError(t, err)
	require.NoError(t, client.StashApplyIndexed(ctx, sha))
	assert.Equal(t, "# local", readFile(t, dir, "README.md"))
}

func mustResolve(t *testing.T, client *git.Client, ref string) string {
	t.Helper()
	sha, err := client.ResolveRef(context.Background(), ref)
	require.NoError(t, err)
	return sha
}

func readFile(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	require.NoError(t, err)
	return string(data)
}
