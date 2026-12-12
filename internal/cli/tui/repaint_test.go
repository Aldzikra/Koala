package tui

import (
	"fmt"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func isClearScreen(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	return fmt.Sprintf("%T", cmd()) == "tea.clearScreenMsg"
}

func TestPeriodicRepaintOnlyWhenChanged(t *testing.T) {
	m, printed := testModel()
	m.repaint.lastView = m.View()

	assert.Nil(t, m.handleRepaint(), "unchanged content does not repaint")

	m.git = gitSnapshot{isRepo: true, branch: "main"}
	m.repaint.lastView = m.View()
	m.git.branch = "feat/x"
	require.True(t, isClearScreen(m.handleRepaint()), "changed content repaints")
	require.Len(t, *printed, 1)
	assert.Contains(t, (*printed)[0], "screen was overwritten by another program")
	assert.Contains(t, (*printed)[0], "ctrl+l redraws")

	m.git.branch = "feat/y"
	require.True(t, isClearScreen(m.handleRepaint()), "the next change repaints again")
	assert.Len(t, *printed, 1, "the overwrite notice is shown only once")
}

func TestRepaintOnFocusAndResize(t *testing.T) {
	m, _ := testModel()

	_, cmd := m.Update(tea.FocusMsg{})
	require.True(t, isClearScreen(cmd), "returning focus repaints")

	_, cmd = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	require.True(t, isClearScreen(cmd), "a resize repaints")
}

func TestRepaintIntervalZeroDisables(t *testing.T) {
	m, _ := testModel()
	m.app.Cfg.UI.RepaintInterval = 0
	assert.Nil(t, m.repaintTick())

	m.app.Cfg.UI.RepaintInterval = 250 * time.Millisecond
	assert.NotNil(t, m.repaintTick())
}

func TestRepaintAfterPermissionCardCloses(t *testing.T) {
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	reply := ask(m, "git_commit")
	setDialogOpened(m, time.Now().Add(-time.Second))

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	require.True(t, <-reply)
	require.NotNil(t, cmd)
	batch, ok := cmd().(tea.BatchMsg)
	require.True(t, ok, "closing the card batches a redraw with the next event")
	require.NotEmpty(t, batch)
	assert.True(t, isClearScreen(batch[0]))
}
