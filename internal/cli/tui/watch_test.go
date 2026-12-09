package tui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/cli/theme"
)

func TestRepoChangedCoalescesReloads(t *testing.T) {
	m, _ := testModel()

	_, cmd := m.Update(repoChangedMsg{})
	require.NotNil(t, cmd)
	assert.True(t, m.reload.inFlight, "the first change starts a load")

	_, cmd = m.Update(repoChangedMsg{})
	assert.Nil(t, cmd, "a change during the load only queues")
	assert.True(t, m.reload.inFlight)
	assert.True(t, m.reload.queued)

	_, cmd = m.Update(gitSnapshotMsg{snapshot: gitSnapshot{
		isRepo: true,
		files:  []fileState{{Path: "a.go", Index: "M", Work: "."}},
	}})
	require.NotNil(t, cmd, "the queued change starts one follow-up load")
	assert.True(t, m.reload.inFlight)
	assert.False(t, m.reload.queued)
	assert.Equal(t, "a.go", m.git.files[0].Path)
}

func TestStatusHighlightExpires(t *testing.T) {
	forceTrueColor(t)
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	now := time.Unix(1000, 0)
	setNow(m, func() time.Time { return now })

	first := gitSnapshot{isRepo: true, files: []fileState{{Path: "a.go", Index: "M", Work: "."}}}
	m.Update(gitSnapshotMsg{snapshot: first})
	assert.True(t, m.git.files[0].ChangedAt.IsZero(), "the initial snapshot is not highlighted")

	now = now.Add(time.Second)
	second := gitSnapshot{isRepo: true, files: []fileState{{Path: "a.go", Index: ".", Work: "M"}}}
	m.Update(gitSnapshotMsg{snapshot: second})
	require.Equal(t, now, m.git.files[0].ChangedAt)
	assert.Contains(t, m.View(), theme.Styles.EarBold.Render("a.go"))

	now = now.Add(statusHighlight)
	assert.NotContains(t, m.View(), theme.Styles.EarBold.Render("a.go"))
	assert.Contains(t, m.View(), theme.Styles.Text.Render("a.go"))
}

func TestWaitRepo(t *testing.T) {
	assert.Nil(t, waitRepo(nil))

	watch := make(chan struct{}, 1)
	watch <- struct{}{}
	cmd := waitRepo(watch)
	require.NotNil(t, cmd)
	assert.IsType(t, repoChangedMsg{}, cmd())

	close(watch)
	assert.Nil(t, waitRepo(watch)(), "a closed watcher ends the wait loop")
}
