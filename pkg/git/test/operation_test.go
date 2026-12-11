package git_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/git"
)

func TestOperationStateAndSequenceInWorktree(t *testing.T) {
	root := t.TempDir()
	sh := func(dir string, args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	write := func(dir, body string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "f"), []byte(body), 0o600))
		sh(dir, "add", "f")
		sh(dir, "commit", "-qm", body)
	}
	sh(root, "init", "-q", "-b", "main")
	sh(root, "config", "user.email", "t@example.com")
	sh(root, "config", "user.name", "t")
	write(root, "base")
	sh(root, "switch", "-qc", "side")
	write(root, "side")
	sh(root, "switch", "-q", "main")
	write(root, "main")

	// A linked worktree keeps its state behind a "gitdir:" file.
	tree := filepath.Join(t.TempDir(), "wt")
	sh(root, "worktree", "add", "-q", "-b", "topic", tree, "main")
	ctx := context.Background()
	client := git.New(tree)
	op, err := client.OperationState(ctx)
	require.NoError(t, err)
	assert.Equal(t, git.OpNone, op.Kind)

	merge := exec.Command("git", "merge", "side")
	merge.Dir = tree
	require.Error(t, merge.Run())
	op, err = client.OperationState(ctx)
	require.NoError(t, err)
	assert.Equal(t, git.OpMerge, op.Kind)
	assert.Equal(t, "topic (current)", op.OursLabel)
	assert.Equal(t, "side (incoming)", op.TheirLabel)

	entries, unmerged, err := client.IndexEntries(ctx)
	require.NoError(t, err)
	require.True(t, unmerged)
	require.NoError(t, client.ChooseSide(ctx, "f", "theirs"))
	require.NoError(t, client.SetIndexEntry(ctx, "f", entries["f"]))
	restored, _, err := client.IndexEntries(ctx)
	require.NoError(t, err)
	assert.Equal(t, entries["f"], restored["f"], "conflict stages come back")

	assert.ErrorIs(t, client.ChooseSide(ctx, "other", "ours"), git.ErrForbidden)
	_, err = client.Sequence(ctx, git.OpMerge, true)
	require.NoError(t, err)
}
