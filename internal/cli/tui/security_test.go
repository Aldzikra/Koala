package tui

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/gitsec"
)

func TestSecuritySectionAndStatusSegment(t *testing.T) {
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	assert.NotContains(t, ansi.Strip(m.View()), "SECURITY")

	m.Update(securityMsg{findings: []gitsec.Finding{
		{Kind: gitsec.UnignoredSecretFile, Severity: gitsec.Critical, Path: ".env"},
		{Kind: gitsec.SecretInStaged, Severity: gitsec.Critical, Path: "config.go", Line: 12},
		{Kind: gitsec.GitignoreMissing, Severity: gitsec.Warning},
		{Kind: gitsec.ConfigAuth, Severity: gitsec.Warning},
	}})
	view := ansi.Strip(m.View())
	for _, want := range []string{"SECURITY", "! .env not ignored", "! secret staged in", "config.go:12", "/security to fix", "! 4"} {
		assert.Contains(t, view, want)
	}
	assert.NotContains(t, view, "git config", "only three findings are listed")
	assert.Contains(t, m.statusBar(), "! 4")

	m.Update(securityMsg{})
	assert.NotContains(t, ansi.Strip(m.View()), "SECURITY")
	assert.NotContains(t, ansi.Strip(m.View()), "! 4")
}

func TestSecurityAuditThrottle(t *testing.T) {
	root := t.TempDir()
	cmd := exec.Command("git", "init")
	cmd.Dir = root
	require.NoError(t, cmd.Run())
	require.NoError(t, os.WriteFile(filepath.Join(root, ".env"), []byte("A=1\n"), 0o600))

	m, _ := testModel()
	m.app.Repo, m.app.RepoRoot = repository.NewService(repository.Options{}), root
	now := time.Unix(1000, 0)
	setNow(m, func() time.Time { return now })

	first := m.auditThrottled()
	require.NotNil(t, first)
	msg, ok := first().(securityMsg)
	require.True(t, ok)
	require.NotEmpty(t, msg.findings)
	assert.Equal(t, ".env", msg.findings[0].Path)

	now = now.Add(3 * time.Second)
	assert.NotNil(t, m.auditThrottled(), "one trailing audit is scheduled")
	assert.True(t, m.audit.scheduled)
	assert.Nil(t, m.auditThrottled(), "and only one")

	now = now.Add(auditInterval)
	_, cmd2 := m.Update(securityDueMsg{})
	assert.False(t, m.audit.scheduled)
	assert.NotNil(t, cmd2)
	assert.Equal(t, now, m.audit.last)
}

func TestMergedPRHintAndCleanupPlan(t *testing.T) {
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.Update(githubSnapshotMsg{snapshot: githubSnapshot{available: true, number: 3, state: "MERGED"}})
	view := ansi.Strip(m.View())
	assert.Contains(t, view, "merged · /cleanup to delete")

	m.git.branch = "feat/x"
	args := json.RawMessage(`{"action":"branch_cleanup"}`)
	m.planCall("github_ops", args)
	var steps []string
	for _, item := range m.split.side.plan {
		steps = append(steps, item.Text)
	}
	assert.Equal(t, []string{"switch to main", "delete remote", "delete local"}, steps)
	m.planResult("github_ops", "ok", false)
	for _, item := range m.split.side.plan {
		assert.Equal(t, planDone, item.State, item.Text)
	}
	assert.Contains(t, cleanupMessage("--all"), "branch_cleanup_all")
	assert.Contains(t, cleanupMessage("feat/y"), `branch="feat/y"`)
	assert.Contains(t, cleanupMessage(""), "current branch")
}

func TestSidebarSectionOrder(t *testing.T) {
	state := sidebarState{security: []gitsec.Finding{{Kind: gitsec.GitignoreMissing, Severity: gitsec.Warning}}}
	text := ansi.Strip(strings.Join(sidebarSections(state, gitSnapshot{isRepo: true, branch: "main"}, assistant.Usage{}, 30, time.Time{}), "\n"))
	last := -1
	for _, header := range []string{"SECURITY", "BRANCH", "CHANGES", "PR\n", "PLAN", "CONTEXT"} {
		at := strings.Index(text, header)
		assert.Greater(t, at, last, header)
		last = at
	}
}
