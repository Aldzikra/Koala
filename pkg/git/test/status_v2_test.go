package git_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/git"
)

func TestParseStatusSnapshotV2(t *testing.T) {
	out := strings.Join([]string{
		"# branch.oid 1111111111111111111111111111111111111111",
		"# branch.head feature/night-fur",
		"# branch.upstream origin/main",
		"# branch.ab +2 -3",
		"1 M. N... 100644 100644 100644 aaaaaaa bbbbbbb src/staged.go",
		"1 .M N... 100644 100644 100644 aaaaaaa bbbbbbb src/work.go",
		"1 D. N... 100644 100644 100644 aaaaaaa 0000000 src/deleted.go",
		"1 .D N... 100644 100644 100644 aaaaaaa 0000000 src/gone.go",
		"2 R. N... 100644 100644 100644 aaaaaaa bbbbbbb R100 src/new.go\tsrc/old.go",
		"? notes.txt",
		"u UU N... 100644 100644 100644 100644 aaaaaaa bbbbbbb ccccccc src/conflict.go",
	}, "\n")

	snap := git.ParseStatusSnapshot(out)
	assert.Equal(t, "feature/night-fur", snap.Branch)
	assert.Equal(t, "origin/main", snap.Upstream)
	assert.Equal(t, "main", snap.Base)
	assert.Equal(t, 2, snap.Ahead)
	assert.Equal(t, 3, snap.Behind)
	assert.Equal(t, 4, snap.Staged, "M., D., R. and the unmerged index side are staged")
	assert.Equal(t, 4, snap.Modified, ".M, .D, UU, and one untracked file")
	assert.Equal(t, 2, snap.Deleted)
	require.Len(t, snap.Files, 7)

	names := make([]string, len(snap.Files))
	for i, file := range snap.Files {
		names[i] = file.Path
	}
	assert.Contains(t, names, "src/new.go")
	assert.NotContains(t, names, "src/old.go", "a rename reports the new path")
	assert.Equal(t, "?", snap.Files[5].Index)
	assert.Equal(t, "src/conflict.go", snap.Files[6].Path)
}

func TestParseStatusSnapshotSelfUpstreamIsNotBase(t *testing.T) {
	out := strings.Join([]string{
		"# branch.head feat/x",
		"# branch.upstream origin/feat/x",
		"# branch.ab +0 -0",
	}, "\n")

	snap := git.ParseStatusSnapshot(out)
	assert.Equal(t, "feat/x", snap.Branch)
	assert.Equal(t, "origin/feat/x", snap.Upstream)
	assert.Empty(t, snap.Base, "a branch pushed with -u tracks itself, not a base")
}

func TestParseStatusSnapshotEdgeCases(t *testing.T) {
	initial := git.ParseStatusSnapshot("# branch.oid (initial)\n# branch.head main")
	assert.True(t, initial.NoCommits)
	assert.Equal(t, "main", initial.Branch)

	detached := git.ParseStatusSnapshot("# branch.oid abc\n# branch.head (detached)")
	assert.Equal(t, "(detached)", detached.Branch)
	assert.False(t, detached.NoCommits)
}

func TestStatusSnapshotReadsPorcelainV2(t *testing.T) {
	dir := initTestRepo(t)
	client := git.New(dir)
	ctx := context.Background()

	require.NoError(t, os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("changed"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new"), 0o600))
	require.NoError(t, client.Add(ctx, []string{"tracked.txt"}))
	require.NoError(t, os.Remove(filepath.Join(dir, "README.md")))

	snap, err := client.StatusSnapshot(ctx)
	require.NoError(t, err)
	assert.NotEmpty(t, snap.Branch)
	assert.GreaterOrEqual(t, snap.Staged, 1, "the modification is staged")
	assert.GreaterOrEqual(t, snap.Modified, 1, "the untracked file counts as work")
	assert.GreaterOrEqual(t, snap.Deleted, 1)
	require.NotEmpty(t, snap.Files)
}
