package tui

import (
	"encoding/json"
	"errors"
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
	for _, want := range []string{"SECURITY", "! .env not ignored", "! secret staged:", "config.go:12", "/security to fix", "! 4"} {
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
	for _, header := range []string{"BRANCH", "CHANGES", "PR\n", "PLAN", "CONTEXT", "SECURITY"} {
		at := strings.Index(text, header)
		assert.Greater(t, at, last, header)
		last = at
	}
}

func TestSecurityStaleAndFoldedReminder(t *testing.T) {
	now := time.Unix(1000, 0)
	state := sidebarState{audit: auditThrottle{stale: true, lastSuccess: now.Add(-2 * time.Minute)}}
	text := ansi.Strip(strings.Join(sidebarSections(state, gitSnapshot{isRepo: true, branch: "main"}, assistant.Usage{}, 30, now), "\n"))
	assert.Contains(t, text, "SECURITY")
	assert.Contains(t, text, "last checked 2m ago")
	assert.Contains(t, text, "/security to recheck")

	withFindings := state
	withFindings.security = []gitsec.Finding{{Kind: gitsec.UnignoredSecretFile, Severity: gitsec.Critical, Path: ".env"}}
	folded := ansi.Strip(renderSidebarAt(withFindings, gitSnapshot{isRepo: true, branch: "main"}, assistant.Usage{}, 40, 6, now))
	assert.Contains(t, folded, "! 1 security issue(s) · /security")
}

func TestSecurityFailureKeepsFindingsAndMarksStale(t *testing.T) {
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	setNow(m, func() time.Time { return time.Unix(1000, 0) })
	findings := []gitsec.Finding{{Kind: gitsec.UnignoredSecretFile, Severity: gitsec.Critical, Path: ".env"}}
	m.Update(securityMsg{findings: findings, at: time.Unix(880, 0)})
	assert.False(t, m.audit.stale)
	assert.Contains(t, ansi.Strip(m.View()), "/security to fix")

	m.Update(securityMsg{err: errors.New("git is busy")})
	assert.True(t, m.audit.stale)
	assert.True(t, m.audit.scheduled, "a retry is scheduled")
	assert.Equal(t, findings, m.split.side.security, "the old findings stay visible")
	view := ansi.Strip(m.View())
	assert.Contains(t, view, "last checked 2m ago")
	assert.Contains(t, view, "to recheck")
	assert.NotContains(t, view, "/security to fix")
}

func TestIgnoreStampBypassesAuditThrottle(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".gitignore")
	require.NoError(t, os.WriteFile(path, []byte("*.log\n"), 0o600))
	first := ignoreStamp(root)

	require.NoError(t, os.WriteFile(path, []byte("*.log\n*.tmp\n"), 0o600))
	assert.NotEqual(t, first, ignoreStamp(root), "editing .gitignore changes the stamp")

	m, _ := testModel()
	m.app.Repo = repository.NewService(repository.Options{})
	m.audit.stamp = first
	assert.NotNil(t, m.applyIgnoreStamp(ignoreStamp(root)), "a changed stamp audits at once")

	m.audit.stamp, m.audit.scheduled = "same", false
	assert.NotNil(t, m.applyIgnoreStamp("same"), "an unchanged stamp still gets a throttled audit")
	assert.True(t, m.audit.scheduled)
	assert.Equal(t, "1m ago", securityAge(time.Unix(1000, 0), time.Unix(1060, 0)))
	assert.Equal(t, "just now", securityAge(time.Unix(1000, 0), time.Unix(1030, 0)))
	assert.Equal(t, "never", securityAge(time.Time{}, time.Unix(1000, 0)))
}
