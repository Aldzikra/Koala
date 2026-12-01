package git_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/aldzikra/koala/pkg/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	runGit(t, dir, "init")
	runGit(t, dir, "config", "user.name", "Test User")
	runGit(t, dir, "config", "user.email", "test@example.com")
	runGit(t, dir, "config", "commit.gpgsign", "false")
	// Set default branch to main
	runGit(t, dir, "checkout", "-b", "main")

	err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Test"), 0o600)
	require.NoError(t, err)
	runGit(t, dir, "add", "README.md")
	runGit(t, dir, "commit", "-m", "initial commit")

	return dir
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	err := cmd.Run()
	require.NoError(t, err, "setup git %v failed", args)
}

func TestClientStatusAndDiff(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()

	// Modify file
	err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Updated"), 0o600)
	require.NoError(t, err)

	status, err := client.Status(ctx)
	require.NoError(t, err)
	assert.Contains(t, status, "README.md")

	diff, err := client.Diff(ctx, false)
	require.NoError(t, err)
	assert.Contains(t, diff, "Updated")

	err = client.Add(ctx, []string{"README.md"})
	require.NoError(t, err)

	stagedDiff, err := client.Diff(ctx, true)
	require.NoError(t, err)
	assert.Contains(t, stagedDiff, "Updated")
}

func TestClientCommitAndLog(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()

	err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("content"), 0o600)
	require.NoError(t, err)
	err = client.Add(ctx, nil)
	require.NoError(t, err)

	err = client.Commit(ctx, git.CommitOptions{Message: "feat: add file"})
	require.NoError(t, err)

	logs, err := client.Log(ctx, 5)
	require.NoError(t, err)
	assert.NotEmpty(t, logs)
	assert.Equal(t, "feat: add file", logs[0].Message)
	assert.Equal(t, "Test User", logs[0].Author)
}

func TestClientBranchesAndSwitch(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()

	err := client.BranchCreate(ctx, git.BranchOptions{Name: "feature/test", Switch: true})
	require.NoError(t, err)

	branches, err := client.Branches(ctx)
	require.NoError(t, err)
	found := false
	for _, b := range branches {
		if b.Name == "feature/test" {
			found = true
			assert.True(t, b.Current)
		}
	}
	assert.True(t, found)

	err = client.Switch(ctx, "main")
	require.NoError(t, err)
}

func TestClientStash(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()

	err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("staged changes"), 0o600)
	require.NoError(t, err)

	err = client.Stash(ctx, git.StashOptions{Action: "push", Message: "work in progress"})
	require.NoError(t, err)

	err = client.Stash(ctx, git.StashOptions{Action: "pop"})
	require.NoError(t, err)
}

func TestClientRejectsForceAndInvalidSubcommand(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()

	// Pushing without remote should fail
	err := client.Push(ctx, git.PushOptions{Remote: "origin", Branch: "main"})
	assert.Error(t, err)
}

func TestIntegrationRemotePushPull(t *testing.T) {
	// Setup bare remote repo
	remoteDir := t.TempDir()
	runGit(t, remoteDir, "init", "--bare")

	// Setup local repo and add remote
	localDir := initTestRepo(t)
	runGit(t, localDir, "remote", "add", "origin", remoteDir)
	runGit(t, localDir, "push", "-u", "origin", "main")

	client := git.New(localDir)
	ctx := context.Background()

	// Make change locally, commit and push
	err := os.WriteFile(filepath.Join(localDir, "remote.txt"), []byte("hello"), 0o600)
	require.NoError(t, err)
	err = client.Add(ctx, nil)
	require.NoError(t, err)
	err = client.Commit(ctx, git.CommitOptions{Message: "remote test commit"})
	require.NoError(t, err)

	err = client.Push(ctx, git.PushOptions{Remote: "origin", Branch: "main"})
	require.NoError(t, err)

	err = client.Fetch(ctx, "origin")
	require.NoError(t, err)

	err = client.Pull(ctx, git.PullOptions{Remote: "origin", Branch: "main"})
	require.NoError(t, err)
}

func TestClientRejectsUnsafeRefs(t *testing.T) {
	client := git.New(initTestRepo(t))
	ctx := context.Background()

	for _, ref := range []string{"--upload-pack=touch pwned", "+main", ":main", "ext::sh -c id", "-f"} {
		require.ErrorIs(t, client.Push(ctx, git.PushOptions{Branch: ref}), git.ErrForbidden, ref)
		require.ErrorIs(t, client.Push(ctx, git.PushOptions{Remote: ref}), git.ErrForbidden, ref)
		require.ErrorIs(t, client.Pull(ctx, git.PullOptions{Remote: ref}), git.ErrForbidden, ref)
		require.ErrorIs(t, client.Fetch(ctx, ref), git.ErrForbidden, ref)
		require.ErrorIs(t, client.Switch(ctx, ref), git.ErrForbidden, ref)
		require.ErrorIs(t, client.BranchCreate(ctx, git.BranchOptions{Name: ref}), git.ErrForbidden, ref)
	}
	require.ErrorIs(t, client.Stash(ctx, git.StashOptions{Action: "clear"}), git.ErrForbidden)
	require.ErrorIs(t, client.Commit(ctx, git.CommitOptions{Message: "x"}), git.ErrNothingToCommit)
}

func TestPushNewBranchAndPullConflict(t *testing.T) {
	remote := t.TempDir()
	runGit(t, remote, "init", "--bare")
	a := initTestRepo(t)
	runGit(t, a, "remote", "add", "origin", remote)
	client := git.New(a)
	ctx := context.Background()
	commit := func(dir, content string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte(content), 0o600))
		runGit(t, dir, "commit", "-am", content)
	}

	// The first push of a new branch sets its upstream without being asked.
	require.NoError(t, client.BranchCreate(ctx, git.BranchOptions{Name: "feat/x", Switch: true}))
	require.NoError(t, client.Push(ctx, git.PushOptions{}))
	require.NoError(t, client.Pull(ctx, git.PullOptions{}))

	b := filepath.Join(t.TempDir(), "b")
	runGit(t, a, "clone", "-b", "feat/x", remote, b)
	runGit(t, b, "config", "user.name", "B")
	runGit(t, b, "config", "user.email", "b@example.com")
	runGit(t, b, "config", "commit.gpgsign", "false")
	commit(b, "theirs")
	runGit(t, b, "push")
	commit(a, "ours")

	require.ErrorIs(t, client.Push(ctx, git.PushOptions{}), git.ErrNonFastForward)
	require.ErrorIs(t, client.Pull(ctx, git.PullOptions{}), git.ErrConflict)
}
