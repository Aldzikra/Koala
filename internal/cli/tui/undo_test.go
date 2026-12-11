package tui

import (
	"os/exec"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/config"
)

func TestUndoArgs(t *testing.T) {
	for input, want := range map[string]string{
		"/undo":           `{"action":"undo","last":true}`,
		"/undo list":      `{"action":"list"}`,
		"/undo 3":         `{"action":"undo","id":3}`,
		"/undo #3 revert": `{"action":"undo","id":3,"revert":true}`,
		"/undo revert":    `{"action":"undo","last":true,"revert":true}`,
		"/redo":           `{"action":"redo"}`,
	} {
		command, rest, _ := strings.Cut(input, " ")
		args, err := undoArgs(command, rest)
		require.NoError(t, err, input)
		assert.JSONEq(t, want, string(args), input)
	}
	for _, input := range []string{"/undo x", "/undo 1 2", "/redo 1"} {
		command, rest, _ := strings.Cut(input, " ")
		_, err := undoArgs(command, rest)
		assert.Error(t, err, input)
	}
}

func TestUndoListCardAndSidebar(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	cmd := exec.Command("git", "init")
	cmd.Dir = root
	require.NoError(t, cmd.Run())

	cfg := &config.Config{RepoRoot: root}
	cfg.DB.Path = ":memory:"
	tools, err := app.OpenTools(cfg)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tools.Close() })
	_, err = tools.Tools.Execute(t.Context(), "write_file", []byte(`{"path":"a.txt","content":"koala\n"}`))
	require.NoError(t, err)

	m, _ := testModel()
	m.app.Tools, m.app.Journal, m.app.RepoRoot = tools.Tools, tools.Journal, root
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.Update(m.loadGit()())
	assert.Contains(t, ansi.Strip(m.View()), "undo 1 · /undo")

	list, err := undoArgs("/undo", "list")
	require.NoError(t, err)
	var text string
	for event := range tools.ToolTurn(t.Context(), "undo", "/undo", list) {
		text += event.Text
	}
	assert.Contains(t, text, "write_file")
	assert.Contains(t, text, "✓ undoable")

	args, err := undoArgs("/undo", "")
	require.NoError(t, err)
	m.perm.mode = modeAll
	reply := make(chan bool, 1)
	m.turn.cancel = func() {}
	m.Update(confirmRequest("undo", args, reply))
	assert.Empty(t, reply, "undo asks even in allow-all mode")
	view := ansi.Strip(m.View())
	for _, want := range []string{"#1 write_file", "koala"} {
		assert.Contains(t, view, want)
	}
}
