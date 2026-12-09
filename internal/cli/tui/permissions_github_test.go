package tui

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	toolpkg "github.com/aldzikra/koala/internal/tool"
)

func TestExplicitApprovalBypassesAllowAll(t *testing.T) {
	m, _ := testModel()
	m.app.Tools = toolpkg.NewService("", toolpkg.NewGitHubOps(nil, nil, toolpkg.GitHubOptions{
		RequireConfirmMerge: true,
	}))
	m.perm.mode = modeAll
	m.turn.cancel = func() {}

	reply := make(chan bool, 1)
	m.Update(confirmRequest("github_ops", json.RawMessage(`{"action":"pr_merge","number":12}`), reply))
	require.NotNil(t, m.dialog, "merge always opens a fresh dialog, even with allow all")
	select {
	case <-reply:
		t.Fatal("the merge was answered without confirmation")
	default:
	}

	setDialogOpened(m, time.Now().Add(-time.Second))
	press(m, typed("y"))
	assert.True(t, <-reply)
}

func TestExplicitApprovalCoversWriteActions(t *testing.T) {
	for _, action := range []string{"pr_merge", "run_rerun", "pr_comment"} {
		t.Run(action, func(t *testing.T) {
			m, _ := testModel()
			m.app.Tools = toolpkg.NewService("", toolpkg.NewGitHubOps(nil, nil, toolpkg.GitHubOptions{
				RequireConfirmMerge: true,
			}))
			m.perm.mode = modeAll
			m.turn.cancel = func() {}

			reply := make(chan bool, 1)
			m.Update(confirmRequest("github_ops", json.RawMessage(`{"action":"`+action+`"}`), reply))
			assert.NotNil(t, m.dialog)
			setDialogOpened(m, time.Now().Add(-time.Second))
			press(m, typed("n"))
			assert.False(t, <-reply)
		})
	}
}

func TestExplicitApprovalReadActionRunsInAllowAll(t *testing.T) {
	m, _ := testModel()
	m.app.Tools = toolpkg.NewService("", toolpkg.NewGitHubOps(nil, nil, toolpkg.GitHubOptions{
		RequireConfirmMerge: true,
	}))
	m.perm.mode = modeAll
	m.turn.cancel = func() {}

	reply := make(chan bool, 1)
	m.Update(confirmRequest("github_ops", json.RawMessage(`{"action":"pr_status"}`), reply))
	assert.Nil(t, m.dialog)
	assert.True(t, <-reply)
}

func TestExplicitApprovalRespectsConfig(t *testing.T) {
	m, _ := testModel()
	m.app.Tools = toolpkg.NewService("", toolpkg.NewGitHubOps(nil, nil, toolpkg.GitHubOptions{
		RequireConfirmMerge: false,
	}))
	m.perm.mode = modeAll
	m.turn.cancel = func() {}

	reply := make(chan bool, 1)
	m.Update(confirmRequest("github_ops", json.RawMessage(`{"action":"pr_merge","number":12}`), reply))
	assert.Nil(t, m.dialog, "require_confirm_merge=false restores plain allow-all behaviour")
	assert.True(t, <-reply)
}
