// card.go is the approval card of tools whose answers are more than yes or no.
// There is no "always" or "allow all" here: each write is its own decision.
package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	toolpkg "github.com/aldzikra/koala/internal/tool"
)

const conflictTool = "conflict_resolve"

var (
	applyOptions = []string{"[y] apply", "[o] take ours", "[t] take theirs", "[e] edit", "[s] skip file"}
	yesNoOptions = []string{"[y] allow", "[n] no, tell koala"}
)

func isCard(tool string) bool { return tool == reviewTool || tool == conflictTool }

// options are the answers of the open dialog.
func (m *model) options() []string {
	if req := m.dialog.req; req.Tool == conflictTool {
		if render.ReviewAction(req.Args) == "apply" {
			return applyOptions
		}
		return yesNoOptions
	}
	return dialogOptions(m.dialog.req.Tool)
}

func (m *model) cardKey(msg tea.KeyMsg) tea.Cmd {
	d := m.dialog
	if d.editing {
		return m.cardInstruction(msg)
	}
	options := m.options()
	switch key := msg.String(); key {
	case "pgup", "ctrl+u":
		d.scroll = max(d.scroll-m.dialogHeight()/2, 0)
	case "pgdown", "ctrl+d":
		d.scroll = min(d.scroll+m.dialogHeight()/2, max(len(d.preview)-m.dialogHeight(), 0))
	case "up", "ctrl+p", "k":
		d.cursor = (d.cursor + len(options) - 1) % len(options)
	case "down", "ctrl+n", "j", "tab":
		d.cursor = (d.cursor + 1) % len(options)
	case "enter":
		return m.cardChoice(options[d.cursor][1:2])
	case "esc", "ctrl+c":
		return m.answer(3)
	default:
		for _, option := range options {
			if option[1:2] == key {
				return m.cardChoice(key)
			}
		}
	}
	return nil
}

// cardChoice acts on the letter of an option.
func (m *model) cardChoice(letter string) tea.Cmd {
	switch letter {
	case "y":
		return m.answer(0)
	case "n":
		return m.answer(3)
	case "e":
		m.dialog.editing, m.dialog.confirmInput = true, ""
	case "c":
		m.nextReviewEvent()
	case "o":
		m.overrideConflict("ours")
	case "t":
		m.overrideConflict("theirs")
	case "s":
		// The call runs and reports the skip instead of writing.
		if card, ok := capability[toolpkg.ConflictCard](m); ok && card.Skip(m.dialog.req.Args) == nil {
			return m.answer(0)
		}
	}
	return nil
}

// capability finds what the dialog's tool offers beyond running.
func capability[T any](m *model) (T, bool) {
	var none T
	if m.app.Tools == nil {
		return none, false
	}
	t, ok := m.app.Tools.Get(m.dialog.req.Tool)
	if !ok {
		return none, false
	}
	return toolpkg.As[T](t)
}

// refreshCard redraws a card after the user changed what it proposes.
func (m *model) refreshCard() {
	m.dialog.preview = m.app.PreviewLines(m.ctx, m.dialog.req.Tool, m.dialog.req.Args, m.previewWidth(m.dialog.req.Tool))
	m.dialog.scroll = 0
}

func (m *model) overrideConflict(side string) {
	if card, ok := capability[toolpkg.ConflictCard](m); ok && card.Override(m.dialog.req.Args, side) == nil {
		m.refreshCard()
	}
}

// cardInstruction collects what the user wants changed. Entering it lets the
// call run, which then returns the instruction instead of writing.
func (m *model) cardInstruction(msg tea.KeyMsg) tea.Cmd {
	d := m.dialog
	switch msg.String() {
	case "esc", "ctrl+c":
		d.editing, d.confirmInput = false, ""
	case "enter":
		if d.confirmInput != "" && m.revise(d.confirmInput) {
			return m.answer(0)
		}
	case "backspace":
		if runes := []rune(d.confirmInput); len(runes) > 0 {
			d.confirmInput = string(runes[:len(runes)-1])
		}
	default:
		switch msg.Type {
		case tea.KeyRunes:
			d.confirmInput += string(msg.Runes)
		case tea.KeySpace:
			d.confirmInput += " "
		}
	}
	return nil
}

// previewWidth is the room a preview line has inside the card. Cards wrap
// their text, so they must account for the sidebar or lines get cut.
func (m *model) previewWidth(tool string) int {
	width := m.width
	if isCard(tool) && m.split.enabled && m.sidebarVisible() {
		width -= sidebarWidth + 4
	}
	return max(min(width, 96), 40) - 6
}

// scrollDialogPreview moves the preview window inside a long card. PgUp and
// PgDn scroll the transcript instead.
func (m *model) scrollDialogPreview(direction int) {
	d := m.dialog
	step := m.dialogHeight()
	if direction < 0 {
		d.scroll = max(d.scroll-step, 0)
		return
	}
	d.scroll = min(d.scroll+step, max(len(d.preview)-step, 0))
}

// dialogHeight is how many preview lines a card shows at once, leaving room
// for the card frame and its options. In split mode it follows the viewport,
// so the options stay pinned at the bottom of the screen.
func (m *model) dialogHeight() int {
	if m.split.enabled {
		_, height := SplitViewportSize(m.width, m.height, m.input.Height(), m.footerHeight(), m.sidebarVisible())
		if m.pendingBar() {
			height = max(height-1, 1)
		}
		return max(height-(6+len(m.options())), 4)
	}
	return max(m.height-18, 4)
}

// dialogPreview windows a long preview so the card, including its options,
// stays inside the viewport. The options follow this window, which makes them
// sticky at the bottom of the card.
func (m *model) dialogPreview() []string {
	d := m.dialog
	height := m.dialogHeight()
	var out []string
	if len(d.preview) <= height {
		out = append(out, d.preview...)
	} else {
		start := min(d.scroll, len(d.preview)-height)
		out = append(out, d.preview[start:start+height]...)
		out = append(out, theme.Styles.Honey.Render("lines "+itoa(start+1)+"-"+itoa(start+height)+" of "+itoa(len(d.preview))+" · ctrl+u/ctrl+d"))
	}
	if d.editing {
		out = append(out, "", theme.Styles.Honey.Render("what should change? enter to send, esc to go back"), "> "+d.confirmInput+"▏")
	}
	return out
}
