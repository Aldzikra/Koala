package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/config"
)

func TestUndoCommand(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	cmd := exec.Command("git", "init")
	cmd.Dir = root
	require.NoError(t, cmd.Run())
	file := filepath.Join(root, "a.txt")
	require.NoError(t, os.WriteFile(file, []byte("old\n"), 0o600))

	cfg := &config.Config{RepoRoot: root}
	cfg.DB.Path = filepath.Join(t.TempDir(), "k.db")
	application, err := app.OpenTools(cfg)
	require.NoError(t, err)
	defer func() { _ = application.Close() }()
	_, err = application.Tools.Execute(t.Context(), "write_file", []byte(`{"path":"a.txt","content":"new\n"}`))
	require.NoError(t, err)

	for _, tc := range []struct {
		args []string
		o    undoOptions
		want string
	}{
		{nil, undoOptions{}, "✓ undoable"},
		{nil, undoOptions{last: true, yes: true}, "undid #1"},
		{[]string{"list"}, undoOptions{}, "↶ undone"},
	} {
		request, err := undoRequest(tc.args, tc.o)
		require.NoError(t, err)
		var out bytes.Buffer
		require.NoError(t, runUndo(t.Context(), &out, application, request, tc.o.yes))
		assert.Contains(t, out.String(), tc.want)
	}
	body, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.Equal(t, "old\n", string(body))

	request, err := undoRequest([]string{"1"}, undoOptions{})
	require.NoError(t, err)
	assert.ErrorContains(t, runUndo(t.Context(), &bytes.Buffer{}, application, request, true), "already undone")
	assert.ErrorIs(t, runUndo(t.Context(), &bytes.Buffer{}, application, request, false), errNeedsYes)
	for _, bad := range [][]string{{"nope"}, {"0"}} {
		_, err := undoRequest(bad, undoOptions{})
		assert.Error(t, err)
	}
	_, err = undoRequest([]string{"1"}, undoOptions{last: true})
	assert.Error(t, err)
}
