package cli_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"

	"github.com/aldzikra/koala/internal/cli"
	"github.com/aldzikra/koala/internal/config"
)

func testModel() (*cli.Model, *[]string) {
	var printed []string
	m := cli.NewModel(context.Background(), &cli.App{
		Cfg:      &config.Config{},
		Confirms: make(chan cli.ConfirmRequest),
	}, func(text string) { printed = append(printed, text) })
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return m, &printed
}

func press(m *cli.Model, keys ...tea.KeyMsg) {
	for _, k := range keys {
		m.Update(k)
	}
}

func typed(text string) tea.KeyMsg        { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)} }
func pressed(kind tea.KeyType) tea.KeyMsg { return tea.KeyMsg{Type: kind} }

func TestCursorKeys(t *testing.T) {
	m, _ := testModel()
	press(m, typed("hello world"), pressed(tea.KeyLeft), pressed(tea.KeyLeft), typed("X"))
	assert.Equal(t, "hello worXld", m.Input().Value())
	press(m, pressed(tea.KeyHome), typed("a"), pressed(tea.KeyEnd), typed("z"))
	assert.Equal(t, "ahello worXldz", m.Input().Value())
	press(m, pressed(tea.KeyCtrlLeft), typed("_"))
	assert.Equal(t, "ahello _worXldz", m.Input().Value())
}

func TestKillYankUndo(t *testing.T) {
	m, _ := testModel()
	press(m, typed("one two"), pressed(tea.KeyCtrlW))
	assert.Equal(t, "one ", m.Input().Value())
	press(m, pressed(tea.KeyCtrlY))
	assert.Equal(t, "one two", m.Input().Value())
	press(m, pressed(tea.KeyCtrlUnderscore), pressed(tea.KeyCtrlUnderscore))
	assert.Equal(t, "one two", m.Input().Value())
}

func TestNewlinesAndHistory(t *testing.T) {
	m, _ := testModel()
	m.Remember("first")
	m.Remember("second")
	press(m, typed(`line1\`), pressed(tea.KeyEnter), typed("line2"))
	assert.Equal(t, "line1\nline2", m.Input().Value())
	assert.Equal(t, 2, m.Input().Height())

	press(m, pressed(tea.KeyUp)) // moves inside the text first
	assert.Equal(t, "line1\nline2", m.Input().Value())
	press(m, pressed(tea.KeyUp))
	assert.Equal(t, "second", m.Input().Value())
	press(m, pressed(tea.KeyUp), pressed(tea.KeyUp))
	assert.Equal(t, "first", m.Input().Value())
	press(m, pressed(tea.KeyDown), pressed(tea.KeyDown))
	assert.Equal(t, "line1\nline2", m.Input().Value(), "the draft comes back")
}

func TestHistorySearch(t *testing.T) {
	m, _ := testModel()
	m.Remember("fix the login bug")
	m.Remember("write docs")
	press(m, typed("draft"), pressed(tea.KeyCtrlR), typed("login"))
	assert.Equal(t, "fix the login bug", m.Input().Value())
	press(m, pressed(tea.KeyEsc))
	assert.Equal(t, "draft", m.Input().Value())
}

func TestCompletion(t *testing.T) {
	m, _ := testModel()
	m.SetFiles([]string{"cmd/main.go", "README.md"})
	press(m, typed("/pus"))
	assert.Len(t, m.Menu(), 1)
	press(m, pressed(tea.KeyTab))
	assert.Equal(t, "/push ", m.Input().Value())

	m.SetInput("")
	press(m, typed("see @main"), pressed(tea.KeyEnter))
	assert.Equal(t, "see @cmd/main.go ", m.Input().Value())
	assert.Equal(t, []string{"cmd/main.go"}, m.Mentions("see @cmd/main.go, and @nope"))
}

func TestCtrlCClearsThenExits(t *testing.T) {
	m, _ := testModel()
	press(m, typed("text"), pressed(tea.KeyCtrlC))
	assert.Empty(t, m.Input().Value())
	_, cmd := m.Update(pressed(tea.KeyCtrlC))
	assert.Nil(t, cmd)
	_, cmd = m.Update(pressed(tea.KeyCtrlC))
	assert.IsType(t, tea.QuitMsg{}, cmd())
}

// ask opens a permission request and returns its answer channel.
func ask(m *cli.Model, tool string) chan bool {
	if !m.Working() {
		m.SetCancel(func() {})
	}
	reply := make(chan bool, 1)
	m.Update(cli.NewConfirmRequest(tool, json.RawMessage(`{"message":"m"}`), reply))
	if m.DialogOpen() {
		m.SetDialogOpened(time.Now().Add(-time.Second))
	}
	return reply
}

func TestPermissionChoices(t *testing.T) {
	t.Run("yes asks again", func(t *testing.T) {
		m, _ := testModel()
		reply := ask(m, "git_commit")
		assert.Contains(t, m.View(), "message: m")
		press(m, pressed(tea.KeyEnter))
		assert.True(t, <-reply)
		ask(m, "git_commit")
		assert.True(t, m.DialogOpen())
	})
	t.Run("don't ask again covers only that tool", func(t *testing.T) {
		m, _ := testModel()
		reply := ask(m, "git_commit")
		press(m, pressed(tea.KeyDown), pressed(tea.KeyEnter))
		assert.True(t, <-reply)
		assert.True(t, <-ask(m, "git_commit"))
		ask(m, "git_push")
		assert.True(t, m.DialogOpen())
	})
	t.Run("allow all covers everything until shift+tab", func(t *testing.T) {
		m, _ := testModel()
		reply := ask(m, "git_commit")
		press(m, typed("3"))
		assert.True(t, <-reply)
		assert.True(t, <-ask(m, "git_push"))
		press(m, pressed(tea.KeyShiftTab))
		ask(m, "git_push")
		assert.True(t, m.DialogOpen())
	})
	t.Run("esc refuses and stops the turn", func(t *testing.T) {
		m, _ := testModel()
		reply := ask(m, "git_push")
		press(m, pressed(tea.KeyEsc))
		assert.False(t, <-reply)
		assert.True(t, m.Interrupted())
		assert.False(t, <-ask(m, "git_push"), "nothing more is asked while stopping")
	})
	t.Run("keys typed before the dialog are ignored", func(t *testing.T) {
		m, _ := testModel()
		ask(m, "git_push")
		m.SetDialogOpened(time.Now())
		press(m, typed("y"), pressed(tea.KeyEnter))
		assert.True(t, m.DialogOpen())
	})
	t.Run("modes", func(t *testing.T) {
		m, _ := testModel()
		press(m, pressed(tea.KeyShiftTab))
		assert.True(t, <-ask(m, "write_file"))
		ask(m, "git_push")
		assert.True(t, m.DialogOpen())
		press(m, typed("1"), pressed(tea.KeyShiftTab))
		assert.Equal(t, cli.ModePlan, m.Mode())
		assert.False(t, <-ask(m, "write_file"))
	})
}

func TestDestructiveDialogRequiresBranchName(t *testing.T) {
	m, _ := testModel()
	m.SetCancel(func() {})
	reply := make(chan bool, 1)
	args := json.RawMessage(`{"action":"branch","sub":"delete","name":"feature","confirm_text":"feature"}`)
	m.Update(cli.NewConfirmRequest("git_ops", args, reply))
	m.SetDialogOpened(time.Now().Add(-time.Second))

	press(m, pressed(tea.KeyEnter))
	assert.True(t, m.DialogOpen(), "allow stays disabled until the name matches")
	select {
	case <-reply:
		t.Fatal("the dialog answered before the branch name was typed")
	default:
	}

	press(m, typed("feature"), pressed(tea.KeyEnter))
	assert.True(t, <-reply)
}

func TestLineDiff(t *testing.T) {
	out := strings.Join(cli.LineDiff("a\nb\nc\n", "a\nB\nc\n"), "\n")
	assert.Equal(t, "   1│ a\n   2│-b\n   2│+B\n   3│ c", out)
	assert.Equal(t, "   1│+new", strings.Join(cli.LineDiff("", "new\n"), "\n"))
}

func TestTab(t *testing.T) {
	tab := pressed(tea.KeyTab)
	for name, tc := range map[string]struct{ in, want string }{
		"empty takes the suggestion": {"", "commit my changes"},
		"command":                    {"/pus", "/push "},
		"mention":                    {"see @READ", "see @README.md "},
		"bare path":                  {"see READ", "see @README.md "},
		"no match is left alone":     {"see zzz", "see zzz"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := testModel()
			m.SetFiles([]string{"cmd/main.go", "cmd/root.go", "README.md"})
			if tc.in != "" {
				press(m, typed(tc.in))
			}
			press(m, tab)
			assert.Equal(t, tc.want, m.Input().Value())
		})
	}
	m, _ := testModel()
	m.SetFiles([]string{"cmd/main.go", "cmd/root.go"})
	press(m, typed("cmd/"), tab)
	assert.Len(t, m.Menu(), 2, "several matches open a menu")
	press(m, pressed(tea.KeyDown), tab)
	assert.Equal(t, "@cmd/root.go ", m.Input().Value())

	m, _ = testModel()
	press(m, typed("/pus"), pressed(tea.KeyEsc), tab)
	assert.Equal(t, "/push ", m.Input().Value(), "tab works after esc closed the menu")
}
