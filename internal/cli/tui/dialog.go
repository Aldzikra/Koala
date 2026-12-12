package tui

import (
	"encoding/json"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/internal/cli/app"
)

// dialog is an open permission question.
type dialog struct {
	req          app.ConfirmRequest
	cursor       int
	opened       time.Time
	confirmInput string   // branch name typed for a destructive action
	preview      []string // computed once, so View never touches the filesystem
	scroll       int      // first preview line of a long review card
	editing      bool     // typing what a review draft should change
}

// dialogDestructive reports the branch that must be typed before a destructive
// git_ops action can run.
func dialogDestructive(req app.ConfirmRequest) (string, bool) {
	var in struct {
		Action      string `json:"action"`
		Sub         string `json:"sub"`
		Name        string `json:"name"`
		ConfirmText string `json:"confirm_text"`
	}
	if err := json.Unmarshal(req.Args, &in); err != nil {
		return "", false
	}
	if strings.TrimSpace(in.Action) != "branch" || strings.TrimSpace(in.Sub) != "delete" ||
		strings.TrimSpace(in.ConfirmText) == "" {
		return "", false
	}
	return strings.TrimSpace(in.Name), true
}

func (m *model) destructiveBlocked() bool {
	branch, destructive := dialogDestructive(m.dialog.req)
	return destructive && m.dialog.confirmInput != branch
}
func (m *model) handleConfirm(req app.ConfirmRequest) tea.Cmd {
	if allow, decided := m.autoAnswer(req); decided {
		req.Reply <- allow
		return m.wait()
	}
	m.endText()
	if req.Slash == "/commit" {
		// Refusing /commit puts the message back in the input for editing.
		m.turn.pendingCmd = "/commit " + app.CommitMessage(req.Args)
	}
	m.dialog = &dialog{
		req:     req,
		opened:  time.Now(),
		preview: m.app.PreviewLines(m.ctx, req.Tool, req.Args, m.previewWidth(req.Tool)),
	}
	if m.split.enabled {
		m.input.Blur()
		m.syncViewport()
	}
	m.turn.status.Set(phaseWaiting, time.Now())
	return nil
}

func dialogOptions(tool string) []string {
	if tool == reviewTool {
		return reviewOptions
	}
	return []string{
		"[y] allow",
		"[t] always for this tool",
		"[a] allow all",
		"[n] no, tell koala",
	}
}

func (m *model) answer(choice int) tea.Cmd {
	d := m.dialog
	if d == nil {
		return nil
	}
	if choice == 0 && m.destructiveBlocked() {
		return nil
	}
	m.dialog = nil
	switch choice {
	case 1:
		m.perm.allowed[d.req.Tool] = true
	case 2:
		m.perm.mode = modeAll
	case 3:
		m.dialog = d
		m.interrupt()
		return tea.Batch(tea.ClearScreen, m.wait())
	}
	m.turn.status.Restore(time.Now())
	m.turn.pendingCmd = ""
	if m.split.enabled {
		m.input.Focus()
		m.syncViewport()
	}
	d.req.Reply <- true
	return tea.Batch(tea.ClearScreen, m.wait())
}

func (m *model) dialogKey(msg tea.KeyMsg) tea.Cmd {
	if time.Since(m.dialog.opened) < dialogGuard {
		return nil
	}
	if msg.String() == "ctrl+o" && !m.split.enabled {
		return m.openPager()
	}
	if m.dialogViewportKey(msg) {
		return nil
	}
	if isCard(m.dialog.req.Tool) {
		return m.cardKey(msg)
	}
	if _, destructive := dialogDestructive(m.dialog.req); destructive {
		// Typing the branch name takes precedence over the y/t/a/n hotkeys.
		if cmd, handled := m.handleDestructiveInput(msg); handled {
			return cmd
		}
	}
	return m.handleDialogChoice(msg)
}

// dialogViewportKey scrolls the conversation even while a permission card is
// open, so a long card does not trap the user at the bottom. The dialog keys
// that choose an answer still reach dialogKey.
func (m *model) dialogViewportKey(msg tea.KeyMsg) bool {
	if !m.split.enabled {
		return false
	}
	switch msg.String() {
	case "pgup":
		m.scrollPage(-1)
	case "pgdown":
		m.scrollPage(1)
	case "ctrl+up":
		m.scrollLine(-1)
	case "ctrl+down":
		m.scrollLine(1)
	case "home":
		m.split.viewport.GotoTop()
		m.split.autoScroll = false
		m.syncViewport()
	case "end":
		m.scrollEnd()
	case "ctrl+o":
		// The split view already has the whole context on screen.
		return false
	default:
		return false
	}
	return true
}

func (m *model) handleDestructiveInput(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "esc", "ctrl+c":
		return m.answer(3), true
	case "backspace":
		if runes := []rune(m.dialog.confirmInput); len(runes) > 0 {
			m.dialog.confirmInput = string(runes[:len(runes)-1])
		}
		return nil, true
	case "ctrl+u":
		m.dialog.confirmInput = ""
		return nil, true
	}
	switch msg.Type {
	case tea.KeyRunes:
		m.dialog.confirmInput += string(msg.Runes)
		return nil, true
	case tea.KeySpace:
		m.dialog.confirmInput += " "
		return nil, true
	}
	return nil, false
}

func (m *model) handleDialogChoice(msg tea.KeyMsg) tea.Cmd {
	count := len(dialogOptions(m.dialog.req.Tool))
	switch msg.String() {
	case "ctrl+u":
		m.scrollDialogPreview(-1)
	case "ctrl+d":
		m.scrollDialogPreview(1)
	case "up", "ctrl+p", "k":
		m.dialog.cursor = (m.dialog.cursor + count - 1) % count
	case "down", "ctrl+n", "j", "tab":
		m.dialog.cursor = (m.dialog.cursor + 1) % count
	case "enter":
		if m.dialog.cursor == 0 && m.destructiveBlocked() {
			return nil
		}
		return m.answer(m.dialog.cursor)
	case "1", "y":
		return m.answer(0)
	case "2", "t":
		return m.answer(1)
	case "3", "a":
		return m.answer(2)
	case "4", "n", "esc", "ctrl+c":
		return m.answer(3)
	case "shift+tab":
		// Same shortcut as the input: move to the next mode, then re-decide.
		m.cycleMode()
		if allow, decided := m.autoAnswer(m.dialog.req); decided && allow {
			return m.answer(0)
		}
	}
	return nil
}

// DialogGuard is how long a permission dialog ignores keys typed just before
// it appeared.
const DialogGuard = dialogGuard
