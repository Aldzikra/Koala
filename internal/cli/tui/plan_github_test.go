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
	require.Len(t, m.split.side.plan, 2)
	assert.Equal(t, "push feat/x", m.split.side.plan[0].Text)
	assert.Equal(t, planTodo, m.split.side.plan[0].State)
	assert.Equal(t, "open PR", m.split.side.plan[1].Text)
	assert.Equal(t, planNow, m.split.side.plan[1].State)

	result("github_ops", "opened #12", false)
	assert.Equal(t, planDone, m.split.side.plan[0].State)
	assert.Equal(t, planDone, m.split.side.plan[1].State)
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
	require.Len(t, m.split.side.plan, 1)
	assert.Equal(t, "open PR", m.split.side.plan[0].Text)
}
