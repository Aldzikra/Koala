package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/gh"
	"github.com/aldzikra/koala/pkg/git"
)

func TestCheckClassification(t *testing.T) {
	cases := map[string]struct {
		check checkSnapshot
		want  checkStateKind
	}{
		"success conclusion": {checkSnapshot{Status: "COMPLETED", Conclusion: "SUCCESS"}, checkOK},
		"neutral conclusion": {checkSnapshot{Status: "COMPLETED", Conclusion: "NEUTRAL"}, checkOK},
		"failed conclusion":  {checkSnapshot{Status: "COMPLETED", Conclusion: "FAILURE"}, checkFailed},
		"timed out":          {checkSnapshot{Status: "COMPLETED", Conclusion: "TIMED_OUT"}, checkFailed},
		"skipped":            {checkSnapshot{Status: "COMPLETED", Conclusion: "SKIPPED"}, checkSkipped},
		"completed no concl": {checkSnapshot{Status: "COMPLETED"}, checkOK},
		"in progress":        {checkSnapshot{Status: "IN_PROGRESS"}, checkRunning},
		"queued":             {checkSnapshot{Status: "QUEUED"}, checkRunning},
		"unknown status":     {checkSnapshot{Status: "MYSTERY"}, checkRunning},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, checkState(tc.check))
		})
	}
}

func TestGitHubCheckCounts(t *testing.T) {
	checks := []checkSnapshot{
		{Status: "COMPLETED", Conclusion: "SUCCESS"},
		{Status: "COMPLETED", Conclusion: "FAILURE"},
		{Status: "IN_PROGRESS"},
		{Status: "COMPLETED", Conclusion: "SKIPPED"},
		{Status: "COMPLETED", Conclusion: "NEUTRAL"},
	}
	ok, failed, running, skipped := githubCheckCounts(checks)
	assert.Equal(t, 2, ok)
	assert.Equal(t, 1, failed)
	assert.Equal(t, 1, running)
	assert.Equal(t, 1, skipped)
	assert.True(t, githubChecksRunning(checks))

	assert.False(t, githubChecksRunning([]checkSnapshot{{Status: "COMPLETED", Conclusion: "SUCCESS"}}))
}

func TestWantsGitHubPoll(t *testing.T) {
	m, _ := testModel()
	m.app.GitHub = gh.New(".")

	assert.False(t, m.wantsGitHubPoll(githubSnapshot{}), "gh unavailable does not poll")
	assert.False(t, m.wantsGitHubPoll(githubSnapshot{available: true}), "no pending checks does not poll")

	snapshot := githubSnapshot{available: true, pending: true}
	assert.True(t, m.wantsGitHubPoll(snapshot))
	assert.True(t, m.githubPolling)
	assert.False(t, m.wantsGitHubPoll(snapshot), "a poll is already scheduled")
}

func TestLoadGitHubWithoutClient(t *testing.T) {
	m, _ := testModel()
	msg := m.loadGitHub()()
	snapshot, ok := msg.(githubSnapshotMsg)
	require.True(t, ok)
	assert.False(t, snapshot.snapshot.available)
}

func TestGitHubSnapshotUpdatesSidebar(t *testing.T) {
	m, _ := testModel()
	m.app.GitHub = gh.New(".")
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	snapshot := githubSnapshot{available: true, number: 12, state: "open", pending: true}
	m.Update(githubSnapshotMsg{snapshot: snapshot})
	assert.Equal(t, 12, m.split.side.github.number)
	assert.True(t, m.split.side.github.available)
	assert.True(t, m.githubPolling, "pending checks schedule the next poll")
}

func TestGitHubPollMessageReloads(t *testing.T) {
	m, _ := testModel()
	m.githubPolling = true
	_, cmd := m.Update(githubPollMsg{})
	assert.False(t, m.githubPolling)
	assert.NotNil(t, cmd)
}

func TestSidebarBaseBranch(t *testing.T) {
	t.Run("open pull request base wins", func(t *testing.T) {
		state := sidebarState{github: githubSnapshot{available: true, number: 12, state: "open", base: "release"}}
		out := ansi.Strip(renderSidebarForTest(state, git.StatusSnapshot{Branch: "feat/x", Base: "main"}, 0, 44, 22))
		assert.Contains(t, out, "base release")
		assert.NotContains(t, out, "base main")
	})

	t.Run("falls back to the repository default", func(t *testing.T) {
		state := sidebarState{github: githubSnapshot{available: true}}
		out := ansi.Strip(renderSidebarForTest(state, git.StatusSnapshot{Branch: "feat/x", Base: "main"}, 0, 44, 22))
		assert.Contains(t, out, "base main")
	})
}

func TestRenderSidebarGitHub(t *testing.T) {
	t.Run("available with checks", func(t *testing.T) {
		snapshot := githubSnapshot{
			available: true, number: 12, state: "open", review: "APPROVED",
			checks: []checkSnapshot{
				{Name: "lint", Status: "COMPLETED", Conclusion: "SUCCESS"},
				{Name: "test", Status: "COMPLETED", Conclusion: "FAILURE"},
				{Name: "build", Status: "IN_PROGRESS"},
				{Name: "docs", Status: "COMPLETED", Conclusion: "SKIPPED"},
			},
		}
		out := renderSidebarForTest(sidebarState{github: snapshot}, git.StatusSnapshot{Branch: "feat/x"}, 0, 29, 26)
		plain := ansi.Strip(out)
		assert.Contains(t, plain, "PR")
		assert.Contains(t, plain, "#12 open · review: approved")
		assert.Contains(t, plain, "checks ✓1 ✗1 ●1 -1")
		assert.Contains(t, plain, "✗ test")
	})

	t.Run("no gh", func(t *testing.T) {
		out := renderSidebarForTest(sidebarState{}, git.StatusSnapshot{Branch: "main"}, 0, 29, 22)
		assert.Contains(t, ansi.Strip(out), "gh not available")
	})

	t.Run("no pull request", func(t *testing.T) {
		out := renderSidebarForTest(sidebarState{github: githubSnapshot{available: true}}, git.StatusSnapshot{Branch: "main"}, 0, 29, 22)
		assert.Contains(t, ansi.Strip(out), "no open pull request")
	})

	t.Run("no checks", func(t *testing.T) {
		snapshot := githubSnapshot{available: true, number: 7, state: "merged"}
		out := renderSidebarForTest(sidebarState{github: snapshot}, git.StatusSnapshot{Branch: "main"}, 0, 29, 22)
		plain := ansi.Strip(out)
		assert.Contains(t, plain, "#7 merged")
		assert.Contains(t, plain, "checks -")
	})
}
