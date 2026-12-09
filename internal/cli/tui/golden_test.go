package tui

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/config"
)

var updateGolden = flag.Bool("update", false, "update golden files")

// goldenNow is the fixed clock every snapshot renders with. Spinner frames,
// elapsed time, and the status phrase must never depend on the wall clock.
var goldenNow = time.Date(2026, time.December, 7, 9, 30, 0, 0, time.UTC)

const (
	goldenWidth  = 120
	goldenHeight = 40
)

func goldenModel(t *testing.T, split bool, print func(string)) *model {
	t.Helper()
	forceTrueColor(t)

	cfg := &config.Config{ModelOverride: "gemini-3-pro"}
	cfg.UI.StatusLang = "en"
	application := &app.App{
		Cfg:      cfg,
		Confirms: make(chan app.ConfirmRequest),
	}
	if print == nil {
		print = func(string) {}
	}

	m := newModel(context.Background(), application, Options{}, print)
	setNow(m, func() time.Time { return goldenNow })
	setStarted(m, goldenNow.Add(-3*time.Second))
	setStatusPicker(m, fixedStatusPicker(phaseThinking))
	m.split.enabled = split
	m.Update(tea.WindowSizeMsg{Width: goldenWidth, Height: goldenHeight})
	return m
}

func fixedStatusPicker(phase phase) *statusPicker {
	picker := newStatusPicker("en", 7)
	picker.Set(phase, goldenNow)
	return picker
}

func joinLines(lines ...string) string { return strings.Join(lines, "\n") }

// emitGoldenScenario feeds the same conversation through either the split
// transcript or the inline scrollback.
func emitGoldenScenario(m *model) {
	m.emitUser("Review the working tree and explain the diff.")
	emitAssistantTest(m, joinLines(
		"## Review",
		"- render loop is small",
		"- parsing is still mixed",
		"",
		"```go",
		"x := 1",
		"```",
		"",
		"| File | + |",
		"| --- | --- |",
		"| tui.go | 12 |",
	))

	m.emitToolCall("git_status", nil)
	m.emitToolResult("git_status", nil, " M internal/cli/tui.go", false)

	m.emitToolCall("git_diff", nil)
	m.emitToolResult("git_diff", nil, "@@ -1,3 +1,3 @@", false)

	m.emitToolCall("git_ops", json.RawMessage(`{"action":"analyze_diff"}`))
	m.emitToolResult("git_ops", json.RawMessage(`{"action":"analyze_diff"}`),
		"M  +42 -9  internal/cli/tui.go  [code]", false)

	m.emitToolCall("read_file", json.RawMessage(`{"path":"internal/cli/tui.go"}`))
	m.emitToolResult("read_file", json.RawMessage(`{"path":"internal/cli/tui.go"}`),
		"42 lines internal/cli/tui.go", false)

	m.emitToolCall("grep", json.RawMessage(`{"pattern":"View"}`))
	m.emitToolResult("grep", json.RawMessage(`{"pattern":"View"}`),
		"internal/cli/tui.go:41:func (m *model) View() string {", false)
}

func TestGoldenSplitTranscript(t *testing.T) {
	m := goldenModel(t, true, nil)
	emitGoldenScenario(m)
	checkGolden(t, "split_transcript", m.View())
}

func TestGoldenInlineTranscript(t *testing.T) {
	var printed []string
	m := goldenModel(t, false, func(text string) { printed = append(printed, text) })
	emitGoldenScenario(m)

	got := joinLines(
		"scrollback:",
		strings.Join(printed, "\n"),
		"",
		"view:",
		m.View(),
	)
	checkGolden(t, "inline_transcript", got)
}

func TestGoldenSplitPermission(t *testing.T) {
	m := goldenModel(t, true, nil)
	m.turn.cancel = func() {}
	reply := make(chan bool, 1)
	m.Update(confirmRequest("git_commit",
		json.RawMessage(`{"message":"feat(cli): add golden snapshots"}`), reply))
	setDialogOpened(m, goldenNow.Add(-time.Second))
	setStatusPicker(m, fixedStatusPicker(phaseWaiting))

	checkGolden(t, "split_permission", m.View())
}

func TestGoldenInlinePermission(t *testing.T) {
	m := goldenModel(t, false, nil)
	m.turn.cancel = func() {}
	reply := make(chan bool, 1)
	m.Update(confirmRequest("git_commit",
		json.RawMessage(`{"message":"feat(cli): add golden snapshots"}`), reply))
	setDialogOpened(m, goldenNow.Add(-time.Second))
	setStatusPicker(m, fixedStatusPicker(phaseWaiting))

	checkGolden(t, "inline_permission", m.View())
}

type goldenFormatCase struct {
	name  string
	tool  string
	args  string
	input string
}

// TestGoldenFormatToolOutput snapshots every formatter behind
// formatToolOutput, including each git_ops action.
func TestGoldenFormatToolOutput(t *testing.T) {
	forceTrueColor(t)

	cases := []goldenFormatCase{
		{
			name:  "status",
			tool:  "git_status",
			input: " M internal/cli/tui.go\nMM pkg/git/client.go\nUU merge.go\nR  old.go -> new.go\n?? new.txt\nworking tree clean",
		},
		{
			name:  "diff",
			tool:  "git_diff",
			input: "diff --git a/x b/x\nindex 33cfac2..67abf84 100644\n--- a/x\n+++ b/x\n#0 @@ -387,7 +387,7 @@ func main() {\n@@ -1,2 +1,2 @@\n-old\n+new\n context\n\\ No newline at end of file",
		},
		{
			name:  "log",
			tool:  "git_log",
			input: "abc1234 (2026-01-01) Alice: fix: x",
		},
		{
			name:  "commit",
			tool:  "git_commit",
			input: "Successfully committed with message: feat: x",
		},
		{
			name:  "staging",
			tool:  "git_add",
			input: "Staged: a.go, b.go",
		},
		{
			name:  "branches",
			tool:  "git_branches",
			input: "* main origin/main\n  develop origin/develop",
		},
		{
			name:  "remote message",
			tool:  "git_push",
			input: "Successfully pushed to remote (protected branch)\n! protected branch\nnon-fast-forward\nfailed to push",
		},
		{
			name:  "stash list",
			tool:  "git_stash",
			args:  `{"sub":"list"}`,
			input: "stash@{0} WIP on main: x",
		},
		{
			name:  "stash show",
			tool:  "git_stash",
			args:  `{"sub":"show"}`,
			input: "@@ -1 +1 @@\n-old\n+new",
		},
		{
			name:  "analyze diff",
			tool:  "git_ops",
			args:  `{"action":"analyze_diff"}`,
			input: "M  +42 -9  internal/cli/tui.go  [code] [RISK:large, SECRET?]\nA  +3 -0  docs/README.md  [docs]\n| File | Category | +/- |\n| --- | --- | --- |\n| internal/cli/tui.go | code | +42 -9 |\n3 file(s) · +42 -9 · dominant category: code",
		},
		{
			name:  "pr summary",
			tool:  "git_ops",
			args:  `{"action":"pr_summary"}`,
			input: "## Summary\n\n- abc1234 fix thing\n\n| File | Category | +/- |\n| --- | --- | --- |\n| internal/cli/tui.go | code | +42 -9 |",
		},
		{
			name:  "hunks",
			tool:  "git_ops",
			args:  `{"action":"hunks"}`,
			input: "@@ -1 +1 @@\n-old\n+new",
		},
		{
			name:  "stage hunks",
			tool:  "git_ops",
			args:  `{"action":"stage_hunks"}`,
			input: "staged hunk(s) #0, #1 from internal/cli/tui.go\nM  +42 -9  internal/cli/tui.go  [code]",
		},
		{
			name:  "unstage",
			tool:  "git_ops",
			args:  `{"action":"unstage"}`,
			input: "unstaged: internal/cli/tui.go",
		},
		{
			name:  "split commits",
			tool:  "git_ops",
			args:  `{"action":"split_commits"}`,
			input: "Staged changes grouped into commits:\n\n1. feat(cli): update tui\n   - internal/cli/tui.go\n2. test(cli): add coverage\n   - internal/cli/test/a_test.go",
		},
		{
			name:  "semantic commit",
			tool:  "git_ops",
			args:  `{"action":"semantic_commit"}`,
			input: "1. feat: add sidebar",
		},
		{
			name:  "ops branch list",
			tool:  "git_ops",
			args:  `{"action":"branch","sub":"list"}`,
			input: "* main  origin/main  ahead 1  behind 2\n  develop  no upstream  ahead 0  behind 0",
		},
		{
			name:  "ops branch create",
			tool:  "git_ops",
			args:  `{"action":"branch","sub":"create"}`,
			input: "Switched to feat/x",
		},
		{
			name:  "ops stash list",
			tool:  "git_ops",
			args:  `{"action":"stash","sub":"list"}`,
			input: "stash@{0} WIP on main: x",
		},
		{
			name:  "ops conflicts",
			tool:  "git_ops",
			args:  `{"action":"conflicts"}`,
			input: "internal/cli/tui.go (2 conflict block(s))\n=== OURS ===\nfunc main() {}\n=== BASE ===\n(missing stage)\n=== THEIRS ===\nfunc other() {}",
		},
		{
			name:  "ops blame",
			tool:  "git_ops",
			args:  `{"action":"blame_context"}`,
			input: "12 | abc1234 | Alice | 2026-01-01 | summary | func main() {}",
		},
		{
			name:  "ops backups",
			tool:  "git_ops",
			args:  `{"action":"backups"}`,
			input: "refs/koala/backup/branch-main  abcd1234  2026-01-01\n  restore files:  git stash apply abcd1234\n  restore branch: git switch -c restore-abcd1234 abcd1234",
		},
		{
			name:  "read file",
			tool:  "read_file",
			input: "12 lines internal/cli/tui.go",
		},
		{
			name:  "list dir",
			tool:  "list_dir",
			input: "internal (dir, 4096 bytes)\nmain.go (file, 120 bytes)",
		},
		{
			name:  "grep",
			tool:  "grep",
			args:  `{"pattern":"main"}`,
			input: "internal/cli/tui.go:3:func main() {}\ninternal/cli/tui.go:9:main loop",
		},
		{
			name:  "grep case insensitive",
			tool:  "grep",
			args:  `{"pattern":"MAIN","case_insensitive":true}`,
			input: "a.go:1:func main() {}",
		},
		{
			name:  "grep invalid regex is literal",
			tool:  "grep",
			args:  `{"pattern":"["}`,
			input: "a.go:1:value [ x",
		},
		{
			name:  "write file",
			tool:  "write_file",
			input: "Successfully wrote 120 bytes to cmd/main.go (created: true)",
		},
		{
			name:  "readme write",
			tool:  "readme_generate",
			args:  `{"mode":"write"}`,
			input: "wrote README.md (42 lines, 1200 bytes, created: false)",
		},
		{
			name:  "readme scan",
			tool:  "readme_generate",
			args:  `{"mode":"scan"}`,
			input: "  \"name\": \"koala\",\n  \"routes\": 3,\n  \"migrations\": true,\n  \"frameworks\": null",
		},
		{
			name:  "fallback",
			tool:  "shell",
			input: "built target with 42 files in internal/cli/tui.go",
		},
	}

	var out strings.Builder
	for _, testCase := range cases {
		args := json.RawMessage(nil)
		if testCase.args != "" {
			args = json.RawMessage(testCase.args)
		}
		formatted := render.FormatToolOutput(testCase.tool, args, testCase.input)
		fmt.Fprintf(&out, "### %s\n", testCase.name)
		fmt.Fprintf(&out, "tool=%s", testCase.tool)
		if testCase.args != "" {
			fmt.Fprintf(&out, " args=%s", testCase.args)
		}
		out.WriteString("\n")
		out.WriteString(strings.Join(formatted, "\n"))
		out.WriteString("\n\n")
	}
	checkGolden(t, "format_tool_output", out.String())
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, []byte(got), 0o644))
		return
	}
	want, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing golden %s; run: go test ./internal/cli/tui -run Golden -update", path)
	}
	require.NoError(t, err)
	if got == string(want) {
		return
	}
	t.Errorf("golden %s changed\n%s", path, firstDifference(string(want), got))
}

// firstDifference reports the first differing line, which is enough to see
// whether a refactor changed layout or only a trailing newline.
func firstDifference(want, got string) string {
	wantLines := strings.Split(want, "\n")
	gotLines := strings.Split(got, "\n")
	for i := 0; i < len(wantLines) || i < len(gotLines); i++ {
		wantLine, gotLine := "", ""
		if i < len(wantLines) {
			wantLine = wantLines[i]
		}
		if i < len(gotLines) {
			gotLine = gotLines[i]
		}
		if wantLine != gotLine {
			return fmt.Sprintf("line %d:\n  want %q\n  got  %q", i+1, wantLine, gotLine)
		}
	}
	return "outputs differ only in length"
}

// emitAssistantTest adds a finished assistant answer the way the model does.
func emitAssistantTest(m *model, text string) {
	if m.split.enabled {
		m.addBlock(transcriptBlock{kind: blockAssistant, raw: text})
		return
	}
	md := render.NewMarkdown(m.width)
	m.printText(md.Write(text) + md.Flush())
}

// setNow injects the render clock.
func setNow(m *model, now func() time.Time) { m.now = now }

// setStarted overrides when the current turn began.
func setStarted(m *model, started time.Time) { m.turn.started = started }

// setStatusPicker replaces the status phrase picker.
func setStatusPicker(m *model, picker *statusPicker) { m.turn.status = picker }
