package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
)

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if handled, cmd := m.handleSnapshotMsg(msg); handled {
		return m, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
		return m, m.repaintNow()
	case tea.FocusMsg:
		return m, m.repaintNow()
	case repaintMsg:
		return m, m.handleRepaint()
	case tickMsg:
		return m, m.handleTick()
	case turnMsg:
		if msg.err != nil {
			return m, m.endTurn(msg.err)
		}
		m.turn.events = msg.events
		return m, m.wait()
	case eventMsg:
		return m, m.handleEvent(msg.event)
	case app.ConfirmRequest:
		return m, m.handleConfirm(msg)
	case turnEndMsg:
		return m, m.endTurn(msg.err)
	case rollbackMsg:
		return m, m.applyRollbackMsg(msg)
	case settingsMsg:
		return m, m.applySettings(msg)
	case tea.MouseMsg:
		return m, m.handleMouse(msg)
	case tea.KeyMsg:
		return m, m.handleKey(msg)
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *model) finishGitSnapshot(snapshot gitSnapshot) tea.Cmd {
	m.reload.inFlight = false
	changed := m.applyGitSnapshot(snapshot)
	m.finishResolved(m.git.conflict)
	cmds := make([]tea.Cmd, 0, 2)
	if m.reload.queued {
		m.reload.queued = false
		if cmd := m.loadGit(); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if changed {
		cmds = append(cmds, highlightTick())
	}
	return tea.Batch(cmds...)
}

// handleRepaint redraws when the content changed or the spinner advanced.
// The notice is printed only once, the first time a periodic repaint actually
// recovers the screen.
func (m *model) handleRepaint() tea.Cmd {
	next := m.repaintTick()
	view := m.View()
	if view == m.repaint.lastView && !m.working() {
		return next
	}
	m.repaint.lastView = view
	cmds := []tea.Cmd{tea.ClearScreen}
	if !m.repaint.noticeShown {
		m.repaint.noticeShown = true
		m.emit(theme.Styles.Fur.Render(
			"screen was overwritten by another program; run background servers in another terminal (ctrl+l redraws)"))
		// The transcript notice changes the split view; remember that frame.
		m.repaint.lastView = m.View()
	}
	if next != nil {
		cmds = append(cmds, next)
	}
	return tea.Batch(cmds...)
}

func (m *model) handleTick() tea.Cmd {
	if !m.working() {
		return nil
	}
	m.turn.frame++
	if m.split.enabled {
		m.syncViewport()
	}
	return tick()
}

// handleSnapshotMsg applies asynchronous sidebar and file-list refreshes so the
// main Update switch stays focused on user input.
func (m *model) handleSnapshotMsg(msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case filesMsg:
		m.menu.files = msg
		return true, nil
	case gitSnapshotMsg:
		return true, m.finishGitSnapshot(msg.snapshot)
	case repoChangedMsg:
		return true, tea.Batch(m.loadGit(), m.watchIgnores(), waitRepo(m.watch))
	case ignoreStampMsg:
		return true, m.applyIgnoreStamp(msg.stamp)
	case securityMsg:
		return true, m.applySecurity(msg)
	case securityDueMsg:
		m.audit.scheduled = false
		return true, m.loadSecurity()
	case securityPollMsg:
		return true, tea.Batch(m.loadSecurity(), m.securityPoll())
	case highlightMsg:
		return true, nil
	case githubSnapshotMsg:
		m.split.side.github = msg.snapshot
		if m.wantsGitHubPoll(msg.snapshot) {
			return true, m.pollGitHub()
		}
		m.githubPolling = false
		return true, nil
	case githubPollMsg:
		m.githubPolling = false
		return true, m.loadGitHub()
	}
	return false, nil
}

// applySecurity stores a finished audit and keeps the last findings when it
// failed, marking them stale until a retry succeeds.
func (m *model) applySecurity(msg securityMsg) tea.Cmd {
	if msg.err != nil {
		m.audit.stale = true
		m.split.side.audit = m.audit
		return m.retrySecurity()
	}
	m.audit.stale = false
	m.audit.scheduled = false
	m.audit.lastSuccess = msg.at
	m.split.side.audit = m.audit
	m.split.side.security = msg.findings
	return nil
}

func (m *model) applySettings(msg settingsMsg) tea.Cmd {
	m.turn.away = false
	if err := m.app.Reload(m.ctx); err != nil {
		msg.err = err
	}
	if msg.err != nil {
		m.emit("  └─ " + theme.Styles.Fur.Render("nothing changed"))
		return nil
	}
	active := m.app.Cfg.Active()
	m.emit("  └─ " + theme.Styles.Sprout.Render("using "+active.Name+" · "+render.Sanitize(active.Model)))
	return nil
}
