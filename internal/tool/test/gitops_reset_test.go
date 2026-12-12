package tool_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/journal"
	"github.com/aldzikra/koala/internal/session"
	"github.com/aldzikra/koala/internal/tool"
)

// resetRepo starts from the shared fixture (one commit on main) and adds a
// second and third commit so a reset has history to drop.
func resetRepo(t *testing.T, policy tool.GitOpsPolicy) (string, *tool.Service) {
	t.Helper()
	root, svc := setupWithConfig(t, tool.Config{GitOps: policy})
	writeRepoFile(t, root, "b.txt", "one\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-m", "add b")
	writeRepoFile(t, root, "b.txt", "two\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-m", "change b")
	return root, svc
}

func TestGitOpsResetModes(t *testing.T) {
	tests := []struct {
		mode, want, status string
	}{
		{"soft", "soft: uncommit 2 commits, changes stay staged", "A  b.txt"},
		{"mixed", "mixed: uncommit 2 commits, changes stay in your files (unstaged)", "?? b.txt"},
		{"keep", "keep: move to ", ""},
	}
	for _, tc := range tests {
		t.Run(tc.mode, func(t *testing.T) {
			root, svc := resetRepo(t, tool.GitOpsPolicy{})
			target := git(t, root, "rev-parse", "HEAD~2")
			res := run(t, svc, "git_ops", `{"action":"reset","mode":"`+tc.mode+`","target":"`+target+`"}`)
			require.Empty(t, res.Error)
			assert.Contains(t, res.Content, tc.want)
			assert.Contains(t, res.Content, "backup: refs/koala/backup/")
			assert.Contains(t, res.Content, "refs/koala/backup/")
			assert.Equal(t, 1, commitCount(t, root))
			if tc.status == "" {
				assert.Empty(t, git(t, root, "status", "--porcelain"))
				_, err := os.Stat(filepath.Join(root, "b.txt"))
				assert.True(t, os.IsNotExist(err), "keep removes the dropped file")
				return
			}
			assert.Contains(t, git(t, root, "status", "--porcelain"), tc.status)
		})
	}
}

func TestGitOpsResetHard(t *testing.T) {
	root, svc := resetRepo(t, tool.GitOpsPolicy{AllowDestructive: true})
	writeRepoFile(t, root, "a.txt", "local edit\n")
	target := git(t, root, "rev-parse", "HEAD~1")

	refused := run(t, svc, "git_ops", `{"action":"reset","mode":"hard","target":"`+target+`"}`)
	assert.Contains(t, refused.Error, "confirm_text")

	res := run(t, svc, "git_ops",
		`{"action":"reset","mode":"hard","target":"`+target+`","confirm_text":"main"}`)
	require.Empty(t, res.Error)
	assert.Contains(t, res.Content, "hard: discard 1 commit AND all uncommitted changes")
	assert.Contains(t, res.Content, "worktree backup: refs/koala/backup/")
	assert.Equal(t, "hello\nworld\n", readRepoFile(t, root, "a.txt"))
	assert.Equal(t, 2, commitCount(t, root))
}

func TestGitOpsResetHardNeedsAllowDestructive(t *testing.T) {
	root, svc := resetRepo(t, tool.GitOpsPolicy{})
	target := git(t, root, "rev-parse", "HEAD~1")
	res := run(t, svc, "git_ops",
		`{"action":"reset","mode":"hard","target":"`+target+`","confirm_text":"main"}`)
	assert.Contains(t, res.Error, "git.allow_destructive: true")

	ops, ok := svc.Get("git_ops")
	require.True(t, ok)
	assert.True(t, tool.RequiresExplicitApproval(ops, []byte(`{"action":"reset","mode":"hard"}`)))
	assert.False(t, tool.RequiresExplicitApproval(ops, []byte(`{"action":"reset","mode":"mixed"}`)))
	assert.True(t, ops.RequiresConfirmation())
}

func TestGitOpsResetPushedCommits(t *testing.T) {
	root, svc := resetRepo(t, tool.GitOpsPolicy{AllowDestructive: true})
	git(t, root, "switch", "-c", "feat/x")
	writeRepoFile(t, root, "c.txt", "c\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-m", "pushed work")
	remote := t.TempDir()
	git(t, remote, "init", "--bare")
	git(t, root, "remote", "add", "origin", remote)
	git(t, root, "push", "-u", "origin", "feat/x")

	target := git(t, root, "rev-parse", "HEAD~1")
	blocked := run(t, svc, "git_ops", `{"action":"reset","mode":"soft","target":"`+target+`"}`)
	assert.Contains(t, blocked.Error, "already pushed")
	assert.Contains(t, blocked.Error, "git revert")

	hard := run(t, svc, "git_ops",
		`{"action":"reset","mode":"hard","target":"`+target+`","confirm_text":"feat/x"}`)
	assert.Contains(t, hard.Error, "refusing")

	confirmed := run(t, svc, "git_ops",
		`{"action":"reset","mode":"mixed","target":"`+target+`","confirm_text":"feat/x"}`)
	require.Empty(t, confirmed.Error)
	assert.Contains(t, confirmed.Content, "force push")
	assert.Contains(t, confirmed.Content, "git revert")
	assert.Equal(t, "pushed work", git(t, root, "log", "-1", "--format=%s", "origin/feat/x"))
}

func TestGitOpsResetProtectedBranch(t *testing.T) {
	root, svc := resetRepo(t, tool.GitOpsPolicy{AllowDestructive: true})
	remote := t.TempDir()
	git(t, remote, "init", "--bare")
	git(t, root, "remote", "add", "origin", remote)
	git(t, root, "push", "-u", "origin", "main")

	target := git(t, root, "rev-parse", "HEAD~1")
	res := run(t, svc, "git_ops",
		`{"action":"reset","mode":"soft","target":"`+target+`","confirm_text":"main"}`)
	assert.Contains(t, res.Error, "protected")
	assert.Equal(t, 3, commitCount(t, root))
}

func TestGitOpsResetPathsOnlyUnstages(t *testing.T) {
	root, svc := resetRepo(t, tool.GitOpsPolicy{})
	writeRepoFile(t, root, "a.txt", "staged\n")
	git(t, root, "add", "a.txt")
	head := git(t, root, "rev-parse", "HEAD")

	res := run(t, svc, "git_ops", `{"action":"reset","paths":["a.txt"]}`)
	require.Empty(t, res.Error)
	assert.Contains(t, res.Content, "paths: unstage")
	assert.Contains(t, git(t, root, "status", "--porcelain"), "M a.txt")
	assert.Equal(t, head, git(t, root, "rev-parse", "HEAD"))
	assert.Contains(t, readRepoFile(t, root, "a.txt"), "staged")

	bad := run(t, svc, "git_ops", `{"action":"reset","mode":"hard","paths":["a.txt"]}`)
	assert.Contains(t, bad.Error, "only changes the index")
}

func TestGitOpsResetRefusesActiveMerge(t *testing.T) {
	root, svc := resetRepo(t, tool.GitOpsPolicy{})
	git(t, root, "switch", "-c", "side")
	writeRepoFile(t, root, "a.txt", "side\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-m", "side")
	git(t, root, "switch", "main")
	writeRepoFile(t, root, "a.txt", "main\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-m", "main")
	cmd := exec.Command("git", "merge", "side")
	cmd.Dir = root
	_ = cmd.Run()

	target := git(t, root, "rev-parse", "HEAD~1")
	res := run(t, svc, "git_ops", `{"action":"reset","mode":"mixed","target":"`+target+`"}`)
	assert.Contains(t, res.Error, "merge is in progress")
	assert.Contains(t, res.Error, "conflict_resolve abort")
}

func TestGitOpsResetUndoRestoresHardState(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	db, err := session.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	log := journal.NewService(journal.NewRepository(db), t.TempDir())
	root, svc := setupWithConfig(t, tool.Config{
		Journal: log,
		GitOps:  tool.GitOpsPolicy{AllowDestructive: true},
	})
	writeRepoFile(t, root, "b.txt", "one\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-m", "add b")
	writeRepoFile(t, root, "a.txt", "local edit\n")
	git(t, root, "add", "a.txt")

	target := git(t, root, "rev-parse", "HEAD~1")
	res := run(t, svc, "git_ops",
		`{"action":"reset","mode":"hard","target":"`+target+`","confirm_text":"main"}`)
	require.Empty(t, res.Error)
	assert.Contains(t, res.Content, "undo: /undo (#")
	assert.Equal(t, "hello\nworld\n", readRepoFile(t, root, "a.txt"))

	undone := run(t, svc, "undo", `{"action":"undo","last":true}`)
	require.Empty(t, undone.Error)
	assert.Contains(t, undone.Content, "undid")
	assert.Equal(t, "local edit\n", readRepoFile(t, root, "a.txt"))
	assert.Contains(t, git(t, root, "status", "--porcelain"), "M  a.txt")
	assert.Contains(t, git(t, root, "log", "-1", "--format=%s"), "add b")

	redone := run(t, svc, "undo", `{"action":"redo"}`)
	require.Empty(t, redone.Error)
	assert.Equal(t, "hello\nworld\n", readRepoFile(t, root, "a.txt"))
	assert.Equal(t, "init", git(t, root, "log", "-1", "--format=%s"))
}

func commitCount(t *testing.T, root string) int {
	t.Helper()
	n, err := strconv.Atoi(git(t, root, "rev-list", "--count", "HEAD"))
	require.NoError(t, err)
	return n
}

func readRepoFile(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	require.NoError(t, err)
	return string(data)
}
