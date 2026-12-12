package tui

import (
	"fmt"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func splitWithTranscript(t *testing.T, height int) *model {
	t.Helper()
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: height})
	for i := 0; i < 120; i++ {
		m.emit(fmt.Sprintf("line %d", i))
	}
	return m
}

func TestDialogViewportScrollsAndKeepsPosition(t *testing.T) {
	m := splitWithTranscript(t, 24)
	reply := ask(m, "git_commit")
	m.View()

	before := m.split.viewport.YOffset
	press(m, pressed(tea.KeyPgUp))
	require.Less(t, m.split.viewport.YOffset, before, "pgup must move the viewport")
	moved := m.split.viewport.YOffset

	m.View()
	assert.Equal(t, moved, m.split.viewport.YOffset, "a render must not snap back to the card")
	assert.True(t, m.pendingBar(), "the card is off screen, so the bar shows")
	assert.Contains(t, m.View(), "permission pending · y allow · n deny · end to show card")

	press(m, pressed(tea.KeyEnd))
	m.View()
	assert.False(t, m.pendingBar())
	assert.True(t, m.split.viewport.AtBottom())
	assert.NotContains(t, m.View(), "permission pending")

	press(m, typed("y"))
	assert.True(t, <-reply)
	assert.Nil(t, m.dialog)
}

func TestAllowWorksWhileCardHidden(t *testing.T) {
	m := splitWithTranscript(t, 24)
	reply := ask(m, "git_commit")
	m.View()
	press(m, pressed(tea.KeyPgUp), pressed(tea.KeyPgUp))
	require.True(t, m.pendingBar())

	press(m, typed("y"))
	assert.True(t, <-reply)
	assert.Nil(t, m.dialog)
}

func TestNewDialogScrollsOnceFromScrolledUp(t *testing.T) {
	m := splitWithTranscript(t, 24)
	m.scrollPage(-1)
	m.View()
	require.False(t, m.split.autoScroll)

	ask(m, "git_commit")
	m.View()
	assert.True(t, m.split.viewport.AtBottom(), "a fresh card is brought into view")

	press(m, pressed(tea.KeyPgUp))
	m.View()
	moved := m.split.viewport.YOffset
	press(m, pressed(tea.KeyDown))
	m.View()
	assert.Equal(t, moved, m.split.viewport.YOffset, "only the first render scrolls")
}

func TestLongCardOptionsStayVisible(t *testing.T) {
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	reply := ask(m, "git_commit")
	var preview []string
	for i := 0; i < 200; i++ {
		preview = append(preview, fmt.Sprintf("preview line %03d", i))
	}
	m.dialog.preview = preview

	view := m.View()
	assert.Contains(t, view, "lines 1-", "the preview is windowed")
	assert.Contains(t, view, "allow all", "options stay at the bottom of the card")
	assert.Contains(t, view, "ctrl+u/ctrl+d")

	press(m, pressed(tea.KeyCtrlD))
	assert.Positive(t, m.dialog.scroll)
	assert.Contains(t, m.View(), "lines 24-")

	press(m, pressed(tea.KeyDown))
	assert.Equal(t, 1, m.dialog.cursor)
	press(m, typed("n"))
	assert.False(t, <-reply)
	assert.Nil(t, m.dialog)
}

func TestInlinePagerShowsTurnAndCard(t *testing.T) {
	m, _ := testModel()
	m.turn.cancel = func() {}
	m.emit("tool said something")
	reply := ask(m, "git_commit")

	press(m, pressed(tea.KeyCtrlO))
	require.True(t, m.pager.active)
	view := m.View()
	assert.Contains(t, view, "tool said something")
	assert.Contains(t, view, "koala wants to run")
	assert.Contains(t, view, "allow all")
	assert.Contains(t, view, "q/esc back")

	press(m, pressed(tea.KeyPgUp))
	assert.Positive(t, len(m.pager.lines))
	press(m, typed("q"))
	assert.False(t, m.pager.active)
	assert.NotNil(t, m.dialog, "leaving the pager keeps the dialog")

	view = m.View()
	assert.Contains(t, view, "ctrl+o view full context")
	press(m, typed("y"))
	assert.True(t, <-reply)
}

func TestResetSlashMessageAsksForMode(t *testing.T) {
	assert.Contains(t, resetMessage(""), "Ask which mode")
	assert.Contains(t, resetMessage("soft HEAD~1"), `"soft HEAD~1"`)
	assert.Contains(t, resetMessage("hard"), "action=reset")
}
