package git_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/git"
)

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
}

func commitAll(t *testing.T, dir, message string) {
	t.Helper()
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", message)
}

func TestDiffStatsFileAndHunks(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()

	original := "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\nl\n"
	changed := "A\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\nL\n"
	writeFile(t, dir, "file.txt", original)
	commitAll(t, dir, "add file")
	writeFile(t, dir, "file.txt", changed)

	stats, err := client.DiffNumstat(ctx, false)
	require.NoError(t, err)
	require.Len(t, stats, 1)
	assert.Equal(t, "file.txt", stats[0].Path)
	assert.Equal(t, "M", stats[0].Status)
	assert.Equal(t, 2, stats[0].Added)
	assert.Equal(t, 2, stats[0].Deleted)

	diff, err := client.DiffFile(ctx, "file.txt", false)
	require.NoError(t, err)
	assert.Contains(t, diff, "+A")

	hunks, err := client.Hunks(ctx, "file.txt", false)
	require.NoError(t, err)
	require.Len(t, hunks, 2)
	assert.Equal(t, 0, hunks[0].Index)
	assert.Contains(t, hunks[0].Header, "@@")
	assert.Contains(t, hunks[0].Patch, "--- a/file.txt")

	require.NoError(t, client.ApplyCached(ctx, hunks[0].Patch, false))
	staged, err := client.Diff(ctx, true)
	require.NoError(t, err)
	assert.Contains(t, staged, "+A")
	assert.NotContains(t, staged, "+L")

	require.NoError(t, client.ApplyCached(ctx, hunks[0].Patch, true))
	staged, err = client.Diff(ctx, true)
	require.NoError(t, err)
	assert.Empty(t, strings.TrimSpace(staged))

	require.NoError(t, client.Add(ctx, []string{"file.txt"}))
	require.NoError(t, client.RestoreStaged(ctx, []string{"file.txt"}))
	staged, err = client.Diff(ctx, true)
	require.NoError(t, err)
	assert.Empty(t, strings.TrimSpace(staged))
}

func TestBranchesStashesAndBackups(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()

	require.NoError(t, client.BranchCreate(ctx, git.BranchOptions{Name: "feat/x", Switch: true}))
	require.NoError(t, client.BranchRename(ctx, "feat/x", "feat/y"))
	require.NoError(t, client.Switch(ctx, "main"))
	require.NoError(t, client.BranchDeleteMerged(ctx, "feat/y"))

	writeFile(t, dir, "README.md", "# Changed")
	require.NoError(t, client.Stash(ctx, git.StashOptions{Action: "push", Message: "wip"}))
	entries, err := client.StashList(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	assert.Equal(t, "stash@{0}", entries[0].Ref)
	assert.Contains(t, entries[0].Message, "wip")

	patch, err := client.StashShow(ctx, entries[0].Ref)
	require.NoError(t, err)
	assert.Contains(t, patch, "Changed")

	require.NoError(t, client.StashApply(ctx, entries[0].Ref, false))
	require.NoError(t, client.StashDrop(ctx, entries[0].Ref))
	entries, err = client.StashList(ctx)
	require.NoError(t, err)
	assert.Empty(t, entries)
	require.NoError(t, client.Add(ctx, []string{"README.md"}))
	require.NoError(t, client.Commit(ctx, git.CommitOptions{Message: "changed"}))

	writeFile(t, dir, "README.md", "# Backup")
	ref, err := client.CreateBackup(ctx, "before tests / risky")
	require.NoError(t, err)
	assert.Contains(t, ref, "refs/koala/backup/")
	assert.NotContains(t, ref, " ")

	backups, err := client.ListBackups(ctx)
	require.NoError(t, err)
	require.Len(t, backups, 1)
	assert.Equal(t, ref, backups[0].Ref)
	assert.NotEmpty(t, backups[0].Hash)
}

func TestConflictsAndBlame(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()

	writeFile(t, dir, "conflict.txt", "base\n")
	commitAll(t, dir, "base")
	runGit(t, dir, "checkout", "-b", "theirs")
	writeFile(t, dir, "conflict.txt", "theirs\n")
	commitAll(t, dir, "theirs")
	runGit(t, dir, "checkout", "main")
	writeFile(t, dir, "conflict.txt", "ours\n")
	commitAll(t, dir, "ours")

	cmd := exec.Command("git", "merge", "theirs")
	cmd.Dir = dir
	_ = cmd.Run() // conflict is expected

	files, err := client.ConflictFiles(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"conflict.txt"}, files)

	base, ours, theirs, err := client.ConflictStages(ctx, "conflict.txt")
	require.NoError(t, err)
	assert.Equal(t, "base\n", base)
	assert.Equal(t, "ours\n", ours)
	assert.Equal(t, "theirs\n", theirs)

	lines, err := client.Blame(ctx, "README.md", 1, 1)
	require.NoError(t, err)
	require.Len(t, lines, 1)
	assert.NotEmpty(t, lines[0].Commit)
	assert.Equal(t, "Test User", lines[0].Author)
	assert.Contains(t, lines[0].Text, "Test")
}

func TestRangesMergeBaseAndValidation(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()

	runGit(t, dir, "checkout", "-b", "feature")
	writeFile(t, dir, "feature.txt", "feature\n")
	commitAll(t, dir, "feature commit")

	base, err := client.MergeBase(ctx, "main", "HEAD")
	require.NoError(t, err)
	assert.NotEmpty(t, base)

	logs, err := client.LogRange(ctx, "main..HEAD", 10)
	require.NoError(t, err)
	require.Len(t, logs, 1)
	assert.Equal(t, "feature commit", logs[0].Message)

	diff, err := client.DiffRange(ctx, "main..HEAD")
	require.NoError(t, err)
	assert.Contains(t, diff, "feature.txt")

	stats, err := client.DiffRangeNumstat(ctx, "main..HEAD")
	require.NoError(t, err)
	require.Len(t, stats, 1)
	assert.Equal(t, "feature.txt", stats[0].Path)
	assert.Equal(t, "A", stats[0].Status)
	assert.Equal(t, 1, stats[0].Added)

	for _, path := range []string{"../secret", "/etc/passwd", "-rf"} {
		_, err := client.DiffFile(ctx, path, false)
		require.ErrorIs(t, err, git.ErrForbidden, path)
		_, err = client.ConflictBlocks(ctx, path)
		require.ErrorIs(t, err, git.ErrForbidden, path)
	}
	require.ErrorIs(t, client.BranchRename(ctx, "-bad", "good"), git.ErrForbidden)
	require.ErrorIs(t, client.BranchDeleteMerged(ctx, "a..b"), git.ErrForbidden)
	_, err = client.LogRange(ctx, "--all", 1)
	require.ErrorIs(t, err, git.ErrForbidden)
	_, err = client.DiffRangeNumstat(ctx, "--all")
	require.ErrorIs(t, err, git.ErrForbidden)
	_, err = client.ResolveRef(ctx, "--all")
	require.ErrorIs(t, err, git.ErrForbidden)
}

func TestConflictBlocksCountsMarkers(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()

	writeFile(t, dir, "conflict.txt", "base\n")
	commitAll(t, dir, "base")
	runGit(t, dir, "checkout", "-b", "side")
	writeFile(t, dir, "conflict.txt", "side\n")
	commitAll(t, dir, "side")
	runGit(t, dir, "checkout", "main")
	writeFile(t, dir, "conflict.txt", "main\n")
	commitAll(t, dir, "main")

	cmd := exec.Command("git", "merge", "side")
	cmd.Dir = dir
	_ = cmd.Run()

	blocks, err := client.ConflictBlocks(ctx, "conflict.txt")
	require.NoError(t, err)
	assert.Equal(t, 1, blocks)

	base, ours, theirs, err := client.ConflictStages(ctx, "conflict.txt")
	require.NoError(t, err)
	assert.Equal(t, "base\n", base)
	assert.Equal(t, "main\n", ours)
	assert.Equal(t, "side\n", theirs)
}

func TestBranchesReportAheadBehind(t *testing.T) {
	dir := initTestRepo(t)
	remote := t.TempDir()
	runGit(t, remote, "init", "--bare")
	runGit(t, dir, "remote", "add", "origin", remote)
	runGit(t, dir, "push", "-u", "origin", "main")

	client := git.New(dir)
	ctx := context.Background()

	writeFile(t, dir, "ahead.txt", "ahead\n")
	commitAll(t, dir, "ahead commit")
	require.NoError(t, client.Fetch(ctx, "origin"))

	branches, err := client.Branches(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, branches)
	var mainBranch git.BranchInfo
	for _, branch := range branches {
		if branch.Name == "main" {
			mainBranch = branch
		}
	}
	assert.True(t, mainBranch.Current)
	assert.Equal(t, "origin/main", mainBranch.Upstream)
	assert.Equal(t, 1, mainBranch.Ahead)
	assert.Equal(t, 0, mainBranch.Behind)
}

func TestRemoteURLStripsCredentials(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()

	runGit(t, dir, "remote", "add", "origin", "https://user:token@example.com/org/repo.git")
	url, err := client.RemoteURL(ctx)
	require.NoError(t, err)
	assert.Equal(t, "https://example.com/org/repo.git", url)
}

func TestResolveRefAndRecordBackup(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()

	writeFile(t, dir, "README.md", "# Stashed")
	require.NoError(t, client.Stash(ctx, git.StashOptions{Action: "push", Message: "wip"}))
	sha, err := client.ResolveRef(ctx, "stash@{0}")
	require.NoError(t, err)
	assert.Len(t, sha, 40)

	ref, err := client.RecordBackup(ctx, "stash-test", sha)
	require.NoError(t, err)
	assert.Contains(t, ref, "refs/koala/backup/")
	assert.True(t, strings.HasSuffix(ref, "-stash-test"))

	backups, err := client.ListBackups(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, backups)
	assert.Equal(t, sha[:7], backups[0].Hash)
}
