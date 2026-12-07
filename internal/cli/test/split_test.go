package cli_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/cli"
	"github.com/aldzikra/koala/pkg/git"
)

func TestResolveLayout(t *testing.T) {
	for name, tc := range map[string]struct {
		mode  string
		tty   bool
		width int
		want  string
		warn  bool
	}{
		"auto wide tty":    {"auto", true, 120, "split", false},
		"auto narrow tty":  {"auto", true, 99, "inline", false},
		"auto pipe":        {"auto", false, 160, "inline", false},
		"explicit split":   {"split", true, 80, "split", false},
		"split on a pipe":  {"split", false, 160, "inline", true},
		"explicit inline":  {"inline", true, 160, "inline", false},
		"empty means auto": {"", true, 120, "split", false},
	} {
		t.Run(name, func(t *testing.T) {
			got, warn := cli.ResolveLayout(tc.mode, tc.tty, tc.width)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.warn, warn)
		})
	}
}

func TestSplitViewportSize(t *testing.T) {
	width, height := cli.SplitViewportSize(120, 40, 1, 1, true)
	assert.Equal(t, 82, width)
	assert.Equal(t, 34, height)

	width, height = cli.SplitViewportSize(120, 40, 1, 1, false)
	assert.Equal(t, 116, width)
	assert.Equal(t, 34, height)

	width, _ = cli.SplitViewportSize(90, 40, 1, 1, true)
	assert.Equal(t, 86, width, "the sidebar is hidden below 100 columns")
}

func TestSidebarVisibilityFollowsWidth(t *testing.T) {
	m, _ := testModel()
	m.SetSplit(true)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	assert.True(t, m.SidebarShown())
	assert.Equal(t, 82, m.ViewportWidth())

	m.Update(tea.WindowSizeMsg{Width: 99, Height: 40})
	assert.False(t, m.SidebarShown())
	assert.True(t, m.Split(), "split stays on the alternate screen")
	view := m.View()
	assert.NotContains(t, view, "CHANGES")
}

func TestRenderSidebar(t *testing.T) {
	t.Run("clean repo", func(t *testing.T) {
		snap := git.StatusSnapshot{
			Branch: "main", Upstream: "origin/main", Base: "main", Ahead: 2, Behind: 1,
		}
		out := cli.RenderSidebarForTest(cli.SidebarState{}, snap, 12_400, 29, 22)
		assert.Contains(t, out, "BRANCH")
		assert.Contains(t, out, "main")
		assert.Contains(t, out, "origin/main")
		assert.Contains(t, out, "↑2")
		assert.Contains(t, out, "↓1 · base main")
		assert.Contains(t, out, "working tree clean")
		assert.Contains(t, out, "no active plan")
		assert.Contains(t, out, "12.4k / 1M")
		assert.Contains(t, out, "backups 0 · /undo")
	})

	t.Run("more than twelve files", func(t *testing.T) {
		var files []git.FileState
		for i := 0; i < 15; i++ {
			files = append(files, git.FileState{Path: fmt.Sprintf("src/file%02d.go", i), Index: "M", Work: "."})
		}
		out := cli.RenderSidebarForTest(cli.SidebarState{}, git.StatusSnapshot{Branch: "main", Staged: 15, Files: files}, 0, 29, 26)
		assert.Contains(t, out, "file00.go")
		assert.Contains(t, out, "file11.go")
		assert.NotContains(t, out, "file12.go")
		assert.Contains(t, out, "… +3 more")
	})

	t.Run("detached and no commits", func(t *testing.T) {
		detached := cli.RenderSidebarForTest(cli.SidebarState{}, git.StatusSnapshot{Branch: "(detached)"}, 0, 29, 22)
		assert.Contains(t, detached, "(detached)")

		empty := cli.RenderSidebarForTest(cli.SidebarState{}, git.StatusSnapshot{Branch: "main", NoCommits: true}, 0, 29, 22)
		assert.Contains(t, empty, "(no commits)")
	})

	t.Run("long paths truncate from the left", func(t *testing.T) {
		snap := git.StatusSnapshot{
			Branch:   "main",
			Modified: 1,
			Files:    []git.FileState{{Path: "internal/cli/very/long/path/component/filename.go", Work: "M", Index: "."}},
		}
		out := cli.RenderSidebarForTest(cli.SidebarState{}, snap, 0, 29, 22)
		assert.Contains(t, out, "…/")
		assert.Contains(t, out, "filename.go")
		assert.NotContains(t, out, "internal/cli/very")
	})
}

func TestPlanTransitions(t *testing.T) {
	m, _ := testModel()
	m.SetSplit(true)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	call := func(tool, args string) {
		m.HandleEvent(assistant.Event{Type: assistant.EventToolCall, Tool: tool, Args: json.RawMessage(args)})
	}
	result := func(tool, text string, failed bool) {
		m.HandleEvent(assistant.Event{Type: assistant.EventToolResult, Tool: tool, Text: text, Failed: failed})
	}

	call("git_ops", `{"action":"analyze_diff"}`)
	require.Len(t, m.Plan(), 1)
	assert.Equal(t, cli.PlanNow, m.Plan()[0].State)
	result("git_ops", "two files changed", false)
	assert.Equal(t, cli.PlanDone, m.Plan()[0].State)

	call("git_ops", `{"action":"split_commits"}`)
	result("git_ops", "1. feat: add sidebar\n2. fix: narrow widths\n3. docs: layout", false)
	plan := m.Plan()
	require.Len(t, plan, 5)
	assert.Equal(t, "analyze diff", plan[0].Text)
	assert.Equal(t, "commit 1/3 feat: add sidebar", plan[1].Text)
	assert.Equal(t, "commit 2/3 fix: narrow widths", plan[2].Text)
	assert.Equal(t, "push branch", plan[4].Text)
	assert.Equal(t, cli.PlanTodo, plan[1].State)

	call("git_commit", `{}`)
	assert.Equal(t, cli.PlanNow, m.Plan()[1].State)
	result("git_commit", "committed", false)
	assert.Equal(t, cli.PlanDone, m.Plan()[1].State)

	call("git_push", `{}`)
	assert.Equal(t, cli.PlanNow, m.Plan()[4].State)
	result("git_push", "pushed", false)
	assert.Equal(t, cli.PlanDone, m.Plan()[4].State)

	call("git_commit", `{}`)
	assert.Equal(t, cli.PlanNow, m.Plan()[2].State)
	result("git_commit", "hook failed", true)
	assert.Equal(t, cli.PlanFailed, m.Plan()[2].State)
}

func TestAutoScrollPausesAndResumes(t *testing.T) {
	m, _ := testModel()
	m.SetSplit(true)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	for i := 0; i < 80; i++ {
		m.Emit(fmt.Sprintf("line %d", i))
	}
	assert.True(t, m.AutoScroll())

	m.ScrollPage(-1)
	assert.False(t, m.AutoScroll())
	assert.Contains(t, m.View(), "↓ new output (end)")

	m.ScrollEnd()
	assert.True(t, m.AutoScroll())
	assert.NotContains(t, m.View(), "↓ new output (end)")
}

func TestPermissionCardRendersInViewport(t *testing.T) {
	m, _ := testModel()
	m.SetSplit(true)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	reply := ask(m, "git_commit")
	m.SetDialogOpened(time.Now().Add(-time.Second))

	view := m.View()
	assert.Contains(t, view, "permission")
	assert.Contains(t, view, "koala wants to run [git]")
	assert.Contains(t, view, "allow all")
	assert.Contains(t, view, "ctrl+b sidebar", "the input footer stays; the card lives in the viewport")

	press(m, typed("y"))
	assert.True(t, <-reply)
}

type fakeClipboard struct {
	text string
	err  error
}

func (f *fakeClipboard) WriteAll(text string) error {
	f.text = text
	return f.err
}

func TestCopyCommand(t *testing.T) {
	m, printed := testModel()
	answer := "## Summary\n\n- fixed the layout\n"
	clip := &fakeClipboard{}
	m.SetLastAnswer(answer)
	m.SetClipboard(clip)

	m.Submit("/copy")
	assert.Equal(t, answer, clip.text)
	assert.Contains(t, strings.Join(*printed, "\n"), "copied the last answer")
}

func TestCopyFallsBackToTempFile(t *testing.T) {
	m, printed := testModel()
	m.SetLastAnswer("answer body")
	m.SetClipboard(&fakeClipboard{err: errors.New("no clipboard")})

	m.Submit("/copy")
	out := strings.Join(*printed, "\n")
	assert.Contains(t, out, "saved to ")
	_, path, ok := strings.Cut(out, "saved to ")
	require.True(t, ok)
	path = strings.TrimSpace(strings.SplitN(path, "\n", 2)[0])
	defer func() { _ = os.Remove(path) }()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "answer body", string(data))
}
