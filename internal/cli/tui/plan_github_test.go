package tui

import (
	"encoding/json"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/assistant"
)

func TestPlanGitHubPRCreate(t *testing.T) {
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.git.branch = "feat/x"

	call := func(tool, args string) {
		m.handleEvent(assistant.Event{Type: assistant.EventToolCall, Tool: tool, Args: json.RawMessage(args)})
	}
	result := func(tool, text string, failed bool) {
		m.handleEvent(assistant.Event{Type: assistant.EventToolResult, Tool: tool, Text: text, Failed: failed})
	}

	call("github_ops", `{"action":"pr_create"}`)
	require.Len(t, m.split.side.plan, 4)
	assert.Equal(t, []string{"create branch", "commit", "push feat/x", "open PR → main"}, planTexts(m.split.side.plan))
	assert.Equal(t, planDone, m.split.side.plan[0].State)
	assert.Equal(t, planDone, m.split.side.plan[1].State)
	assert.Equal(t, planNow, m.split.side.plan[2].State)
	assert.Equal(t, planNow, m.split.side.plan[3].State)

	result("github_ops", "opened #12", false)
	for _, item := range m.split.side.plan {
		assert.Equal(t, planDone, item.State, item.Text)
	}
}

func TestPlanGitHubFlowTransitions(t *testing.T) {
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.git.branch = "main"
	m.git.base = "main"
	m.setPlan("inspect code", planDone)

	call := func(tool, args string) {
		m.handleEvent(assistant.Event{Type: assistant.EventToolCall, Tool: tool, Args: json.RawMessage(args)})
	}
	result := func(tool, text string, failed bool) {
		m.handleEvent(assistant.Event{Type: assistant.EventToolResult, Tool: tool, Text: text, Failed: failed})
	}

	call("git_switch", `{"branch":"feat/x","create":true}`)
	require.Equal(t, []string{"create branch", "commit", "push feat/x", "open PR → main"}, planTexts(m.split.side.plan))
	assert.Equal(t, planNow, m.split.side.plan[0].State)
	result("git_switch", "Switched to feat/x", false)
	assert.Equal(t, planDone, m.split.side.plan[0].State)

	m.git.branch = "feat/x"
	call("git_commit", `{"message":"feat: x"}`)
	assert.Equal(t, planNow, m.split.side.plan[1].State)
	result("git_commit", "committed", false)
	assert.Equal(t, planDone, m.split.side.plan[1].State)

	call("git_push", `{}`)
	assert.Equal(t, planNow, m.split.side.plan[2].State)
	result("git_push", "pushed", false)
	assert.Equal(t, planDone, m.split.side.plan[2].State)

	call("github_ops", `{"action":"pr_create","head":"feat/x","base":"main"}`)
	assert.Equal(t, planNow, m.split.side.plan[3].State)
	result("github_ops", "opened #12", false)
	for _, item := range m.split.side.plan {
		assert.Equal(t, planDone, item.State, item.Text)
	}
}

func planTexts(items []planItem) []string {
	texts := make([]string, 0, len(items))
	for _, item := range items {
		texts = append(texts, item.Text)
	}
	return texts
}

func TestPlanGitHubRunWait(t *testing.T) {
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	m.handleEvent(assistant.Event{Type: assistant.EventToolCall, Tool: "github_ops", Args: json.RawMessage(`{"action":"run_wait"}`)})
	require.Len(t, m.split.side.plan, 1)
	assert.Equal(t, "wait for checks", m.split.side.plan[0].Text)
	assert.Equal(t, planNow, m.split.side.plan[0].State)

	m.handleEvent(assistant.Event{Type: assistant.EventToolResult, Tool: "github_ops", Text: "run 1 CI success", Failed: true})
	assert.Equal(t, planFailed, m.split.side.plan[0].State)
}

func TestPlanGitHubPRCreateWithoutBranch(t *testing.T) {
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.git.branch = ""

	m.handleEvent(assistant.Event{Type: assistant.EventToolCall, Tool: "github_ops", Args: json.RawMessage(`{"action":"pr_create"}`)})
	require.Len(t, m.split.side.plan, 4)
	assert.Equal(t, "push branch", m.split.side.plan[2].Text)
	assert.Equal(t, "open PR → main", m.split.side.plan[3].Text)
}
