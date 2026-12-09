package render_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/cli/render"
)

func TestGitHubToolMetadata(t *testing.T) {
	args := json.RawMessage(`{"action":"pr_merge","number":12,"method":"squash"}`)
	assert.Equal(t, "gh", render.ToolCategory("github_ops", args))
	assert.Equal(t, "ops pr_merge", render.ToolLabel("github_ops", args))
	assert.Equal(t, "method: squash  number: 12", render.ToolArgsSummary("github_ops", args))
	assert.Equal(t, lipgloss.Color("#A371F7"), render.ActivityColor("gh"))

	scan := json.RawMessage(`{"mode":"scan"}`)
	assert.Equal(t, "read", render.ToolCategory("workflow_generate", scan))
	assert.Equal(t, "workflows scan", render.ToolLabel("workflow_generate", scan))

	write := json.RawMessage(`{"mode":"write","workflow":"ci"}`)
	assert.Equal(t, "write", render.ToolCategory("workflow_generate", write))
	assert.Equal(t, "workflows write", render.ToolLabel("workflow_generate", write))
	assert.Equal(t, "workflow: ci", render.ToolArgsSummary("workflow_generate", write))

	forceTrueColor(t)
	call := ansi.Strip(render.ToolCall("github_ops", args, 80))
	assert.Contains(t, call, "[gh]")
	assert.Contains(t, call, "ops pr_merge")
	assert.Contains(t, call, "method: squash")
}

func TestFormatToolOutputGitHub(t *testing.T) {
	forceTrueColor(t)
	ansiGitHub := foregroundCode("#A371F7")

	cases := []toolFormatCase{
		{
			name: "pr status",
			tool: "github_ops",
			args: `{"action":"pr_status"}`,
			input: "#12 Add PR sidebar\n" +
				"state OPEN · draft no · review APPROVED · mergeable CLEAN\n" +
				"branch feat/x → main\nauthor me\nurl https://github.com/o/r/pull/12\n" +
				"checks:\n  ok lint SUCCESS\n  fail test FAILURE\n  … build IN_PROGRESS",
			checks: [][]string{
				{ansiGitHub, ansiText},
				{ansiTOk},
				{ansiTSky, ansiEar},
				{ansiTBark},
				{ansiTSky},
				{ansiTMeta},
				{ansiTOk},
				{ansiTErr},
				{ansiTWarn},
			},
		},
		{
			name:  "pr list",
			tool:  "github_ops",
			args:  `{"action":"pr_list"}`,
			input: "#12 OPEN no APPROVED feat/x → main  Add PR sidebar",
			checks: [][]string{
				{ansiGitHub, ansiTOk, ansiTSky, ansiEar},
			},
		},
		{
			name:  "pr comments",
			tool:  "github_ops",
			args:  `{"action":"pr_comments"}`,
			input: "review src/tui.go:12 @me: looks good\ndiscussion @you: thanks",
			checks: [][]string{
				{ansiTLav, ansiTSky, ansiTBark},
				{ansiTLav, ansiTBark},
			},
		},
		{
			name:  "runs list",
			tool:  "github_ops",
			args:  `{"action":"runs_list"}`,
			input: "123 CI COMPLETED/SUCCESS feat/x 2026-12-09T09:30:00Z",
			checks: [][]string{
				{ansiTBark, ansiTOk, ansiTSky},
			},
		},
		{
			name: "run view",
			tool: "github_ops",
			args: `{"action":"run_view"}`,
			input: "run 123 CI COMPLETED/SUCCESS branch feat/x\nurl https://github.com/o/r/actions/runs/123\n" +
				"jobs:\n  ok job lint SUCCESS\n    ok Checkout success\n" +
				"failed log test (last 1 lines):\n  internal/x.go:12: reading config",
			checks: [][]string{
				{ansiTMeta, ansiTBark, ansiTSky},
				{ansiTDim},
				{ansiTDim},
				{ansiTOk},
				{ansiTDim},
				{ansiTErr},
				{ansiTSky},
			},
		},
		{
			name: "workflow write",
			tool: "workflow_generate",
			args: `{"mode":"write"}`,
			input: "wrote .github/workflows/ci.yml (23 lines, 512 bytes, created: true)\n" +
				"  jobs: lint, test\ndiff:\n--- .github/workflows/ci.yml\n+++ .github/workflows/ci.yml\n" +
				"-name: Old\n+name: CI",
			checks: [][]string{
				{ansiTOk},
				{ansiTMeta, ansiTSky},
				{ansiTMeta},
				{ansiText},
				{ansiText},
				{ansiDel},
				{ansiAdd},
			},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			args := json.RawMessage(testCase.args)
			output := render.FormatToolOutput(testCase.tool, args, testCase.input)
			require.Len(t, output, len(testCase.checks), "one styled line per input line")
			for i, wanted := range testCase.checks {
				for _, marker := range wanted {
					assert.Contains(t, output[i], marker, "line %d: %q", i, ansi.Strip(output[i]))
				}
			}
			assert.Equal(t, render.Sanitize(testCase.input), ansi.Strip(strings.Join(output, "\n")),
				"colouring must not change the text")
		})
	}
}
