package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
)

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
		return m, nil
	case filesMsg:
		m.menu.files = msg
		return m, nil
	case gitSnapshotMsg:
		m.git = msg.snapshot
		return m, nil
	case tickMsg:
		if !m.working() {
			return m, nil
		}
		m.turn.frame++
		if m.split.enabled {
			m.syncViewport()
		}
		return m, tick()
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
