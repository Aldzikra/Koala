package tui

import (
	"encoding/json"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/internal/cli/theme"
)

// rollbackMsg reports the outcome of an undo triggered from the checks prompt.
type rollbackMsg struct {
	text    string
	failure string
	err     error
}

// rollbackToken reads the token a change tool prints on its last line.
func rollbackToken(text string) string {
	const marker = "rollback token:"
	index := strings.LastIndex(text, marker)
	if index < 0 {
		return ""
	}
	return strings.TrimSpace(strings.SplitN(text[index+len(marker):], "\n", 2)[0])
}

// handleRollbackKey answers the [r]/[f]/[k] prompt shown after a failed check.
// It only takes over when the input box is empty, so normal typing still works.
func (m *model) handleRollbackKey(k, value string) (tea.Cmd, bool) {
	if !m.turn.offerRoll || value != "" {
		return nil, false
	}
	switch strings.ToLower(k) {
	case "r":
		token := m.turn.rollback
		m.turn.offerRoll = false
		return m.runRollback(token), true
	case "f":
		m.turn.offerRoll = false
		return m.submit("The checks failed after that change. Read the failure output carefully, fix the code with edit_file or apply_changes, then run the failing check again. Do not revert unless the fix is impossible."), true
	case "k":
		m.turn.offerRoll = false
		m.emit("  └─ " + theme.Styles.Fur.Render("kept the changes"))
		return nil, true
	}
	return nil, false
}

// runRollback undoes the recorded transaction through apply_changes.
func (m *model) runRollback(token string) tea.Cmd {
	args, err := json.Marshal(map[string]string{"rollback": token})
	if err != nil {
		m.emit(errorLine(err.Error()))
		return nil
	}
	return func() tea.Msg {
		result, execErr := m.app.Tools.Execute(m.ctx, "apply_changes", args)
		return rollbackMsg{text: result.Content, failure: result.Error, err: execErr}
	}
}

// applyRollbackMsg shows the rollback result and refreshes the snapshots.
func (m *model) applyRollbackMsg(msg rollbackMsg) tea.Cmd {
	switch {
	case msg.err != nil:
		m.emit(errorLine(msg.err.Error()))
		return nil
	case msg.failure != "":
		m.emit(errorLine(msg.failure))
		return nil
	}
	m.turn.rollback = ""
	m.setPlan("run checks", planFailed)
	m.emit("  └─ " + theme.Styles.Sprout.Render(msg.text))
	return tea.Batch(m.loadFiles, m.loadGit())
}
