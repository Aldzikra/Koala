package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/assistant"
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
			got, warn := ResolveLayout(tc.mode, tc.tty, tc.width)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.warn, warn)
		})
	}
}

func TestSplitViewportSize(t *testing.T) {
	width, height := SplitViewportSize(120, 40, 1, 1, true)
	assert.Equal(t, 82, width)
	assert.Equal(t, 33, height)

	width, height = SplitViewportSize(120, 40, 1, 1, false)
	assert.Equal(t, 116, width)
	assert.Equal(t, 33, height)

	width, _ = SplitViewportSize(90, 40, 1, 1, true)
	assert.Equal(t, 86, width, "the sidebar is hidden below 100 columns")
}

func TestSidebarVisibilityFollowsWidth(t *testing.T) {
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	assert.True(t, m.sidebarVisible())
	assert.Equal(t, 82, m.split.viewport.Width)

	m.Update(tea.WindowSizeMsg{Width: 99, Height: 40})
	assert.False(t, m.sidebarVisible())
	assert.True(t, m.split.enabled, "split stays on the alternate screen")
	view := m.View()
	assert.NotContains(t, view, "CHANGES")
}

func TestRenderSidebar(t *testing.T) {
	t.Run("clean repo", func(t *testing.T) {
		snap := git.StatusSnapshot{
			Branch: "main", Upstream: "origin/main", Base: "main", Ahead: 2, Behind: 1,
		}
		out := renderSidebarForTest(sidebarState{}, snap, 12_400, 29, 22)
		assert.Contains(t, out, "BRANCH")
		assert.Contains(t, out, "main")
		assert.Contains(t, out, "origin/main")
		assert.Contains(t, out, "↑2")
		assert.Contains(t, out, "↓1 · base main")
		assert.Contains(t, out, "working tree clean")
		assert.Contains(t, out, "no active plan")
		assert.Contains(t, out, "12.4k / 1M")
		assert.Contains(t, out, "undo 0 · /undo")
	})

	t.Run("more than twelve files", func(t *testing.T) {
		var files []git.FileState
		for i := 0; i < 15; i++ {
			files = append(files, git.FileState{Path: fmt.Sprintf("src/file%02d.go", i), Index: "M", Work: "."})
		}
		out := renderSidebarForTest(sidebarState{}, git.StatusSnapshot{Branch: "main", Staged: 15, Files: files}, 0, 29, 26)
		assert.Contains(t, out, "file00.go")
		assert.Contains(t, out, "file11.go")
		assert.NotContains(t, out, "file12.go")
		assert.Contains(t, out, "… +3 more")
	})

	t.Run("detached and no commits", func(t *testing.T) {
		detached := renderSidebarForTest(sidebarState{}, git.StatusSnapshot{Branch: "(detached)"}, 0, 29, 22)
		assert.Contains(t, detached, "(detached)")

		empty := renderSidebarForTest(sidebarState{}, git.StatusSnapshot{Branch: "main", NoCommits: true}, 0, 29, 22)
		assert.Contains(t, empty, "(no commits)")
	})

	t.Run("editor status letters", func(t *testing.T) {
		snap := git.StatusSnapshot{
			Branch: "main", Staged: 1, Modified: 2,
			Files: []git.FileState{
				{Path: "staged.go", Index: "M", Work: "."},
				{Path: "partial.go", Index: "M", Work: "M"},
				{Path: "untracked.txt", Index: "?", Work: "?"},
				{Path: "conflict.go", Index: "U", Work: "U"},
			},
		}
		out := ansi.Strip(renderSidebarForTest(sidebarState{}, snap, 0, 44, 22))
		assert.Contains(t, out, "1 staged · 2 changed · 0 untracked")
		assert.Contains(t, out, "M staged.go")
		assert.Contains(t, out, "±M partial.go")
		assert.Contains(t, out, "U untracked.txt")
		assert.Contains(t, out, "! conflict.go")
	})

	t.Run("long paths truncate from the left", func(t *testing.T) {
		snap := git.StatusSnapshot{
			Branch:   "main",
			Modified: 1,
			Files:    []git.FileState{{Path: "internal/cli/very/long/path/component/filename.go", Work: "M", Index: "."}},
		}
		out := renderSidebarForTest(sidebarState{}, snap, 0, 29, 22)
		assert.Contains(t, out, "…/")
		assert.Contains(t, out, "filename.go")
		assert.NotContains(t, out, "internal/cli/very")
	})
}

func TestBranchSegmentCounts(t *testing.T) {
	m, _ := testModel()
	m.git = gitSnapshot{isRepo: true, branch: "main", files: []fileState{
		{Path: "added.go", Index: "A", Work: "."},
		{Path: "modified.go", Index: ".", Work: "M"},
		{Path: "untracked.txt", Index: "?", Work: "?"},
		{Path: "deleted.go", Index: ".", Work: "D"},
		{Path: "partial.go", Index: "M", Work: "M"},
		{Path: "conflict.go", Index: "U", Work: "U"},
	}}
	assert.Equal(t, "main  A1 M3 U1 D1", m.branchSegment().plain)
}

func TestPlanTransitions(t *testing.T) {
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	call := func(tool, args string) {
		m.handleEvent(assistant.Event{Type: assistant.EventToolCall, Tool: tool, Args: json.RawMessage(args)})
	}
	result := func(tool, text string, failed bool) {
		m.handleEvent(assistant.Event{Type: assistant.EventToolResult, Tool: tool, Text: text, Failed: failed})
	}

	call("git_ops", `{"action":"analyze_diff"}`)
	require.Len(t, m.split.side.plan, 1)
	assert.Equal(t, planNow, m.split.side.plan[0].State)
	result("git_ops", "two files changed", false)
	assert.Equal(t, planDone, m.split.side.plan[0].State)

	call("git_ops", `{"action":"split_commits"}`)
	result("git_ops", "1. feat: add sidebar\n2. fix: narrow widths\n3. docs: layout", false)
	plan := m.split.side.plan
	require.Len(t, plan, 5)
	assert.Equal(t, "analyze diff", plan[0].Text)
	assert.Equal(t, "commit 1/3 feat: add sidebar", plan[1].Text)
	assert.Equal(t, "commit 2/3 fix: narrow widths", plan[2].Text)
	assert.Equal(t, "push branch", plan[4].Text)
	assert.Equal(t, planTodo, plan[1].State)

	call("git_commit", `{}`)
	assert.Equal(t, planNow, m.split.side.plan[1].State)
	result("git_commit", "committed", false)
	assert.Equal(t, planDone, m.split.side.plan[1].State)

	call("git_push", `{}`)
	assert.Equal(t, planNow, m.split.side.plan[4].State)
	result("git_push", "pushed", false)
	assert.Equal(t, planDone, m.split.side.plan[4].State)

	call("git_commit", `{}`)
	assert.Equal(t, planNow, m.split.side.plan[2].State)
	result("git_commit", "hook failed", true)
	assert.Equal(t, planFailed, m.split.side.plan[2].State)
}

func TestAutoScrollPausesAndResumes(t *testing.T) {
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	for i := 0; i < 80; i++ {
		m.emit(fmt.Sprintf("line %d", i))
	}
	assert.True(t, m.split.autoScroll)

	m.scrollPage(-1)
	assert.False(t, m.split.autoScroll)
	assert.Contains(t, m.View(), "↓ new output (end)")

	m.scrollEnd()
	assert.True(t, m.split.autoScroll)
	assert.NotContains(t, m.View(), "↓ new output (end)")
}

func TestPermissionCardRendersInViewport(t *testing.T) {
	m, _ := testModel()
	m.split.enabled = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	reply := ask(m, "git_commit")
	setDialogOpened(m, time.Now().Add(-time.Second))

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
	setLastAnswer(m, answer)
	setClipboard(m, clip)

	m.submit("/copy")
	assert.Equal(t, answer, clip.text)
	assert.Contains(t, strings.Join(*printed, "\n"), "copied the last answer")
}

func TestCopyFallsBackToTempFile(t *testing.T) {
	m, printed := testModel()
	setLastAnswer(m, "answer body")
	setClipboard(m, &fakeClipboard{err: errors.New("no clipboard")})

	m.submit("/copy")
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

// renderSidebarForTest renders the sidebar from a plain git snapshot.
func renderSidebarForTest(state sidebarState, snap git.StatusSnapshot, tokens, width, height int) string {
	files := make([]fileState, 0, len(snap.Files))
	for _, file := range snap.Files {
		files = append(files, fileState{Path: file.Path, Index: file.Index, Work: file.Work})
	}
	return renderSidebar(state, gitSnapshot{
		isRepo:    true,
		branch:    snap.Branch,
		upstream:  snap.Upstream,
		base:      snap.Base,
		ahead:     snap.Ahead,
		behind:    snap.Behind,
		staged:    snap.Staged,
		modified:  snap.Modified,
		deleted:   snap.Deleted,
		noCommits: snap.NoCommits,
		files:     files,
	}, assistant.Usage{InputTokens: tokens}, width, height)
}

// setLastAnswer sets the raw answer /copy will use.
func setLastAnswer(m *model, answer string) { m.split.lastAnswer = answer }

// setClipboard replaces the clipboard used by /copy.
func setClipboard(m *model, w clipboardWriter) { m.split.clipboard = w }
