package tui

import (
	tea "github.com/charmbracelet/bubbletea"
)

// --- scrolling ----------------------------------------------------------

func (m *model) scrollPage(direction int) {
	if !m.split.enabled {
		return
	}
	if direction < 0 {
		m.split.viewport.PageUp()
		m.split.autoScroll = false
	} else {
		m.split.viewport.PageDown()
		m.split.autoScroll = m.split.viewport.AtBottom()
	}
	m.syncViewport()
}

func (m *model) scrollLine(direction int) {
	if !m.split.enabled {
		return
	}
	if direction < 0 {
		m.split.viewport.ScrollUp(1)
		m.split.autoScroll = false
	} else {
		m.split.viewport.ScrollDown(1)
		m.split.autoScroll = m.split.viewport.AtBottom()
	}
}

func (m *model) scrollEnd() {
	if !m.split.enabled {
		return
	}
	m.split.viewport.GotoBottom()
	m.split.autoScroll = true
}

func (m *model) scrollSidebar(delta int) {
	m.split.side.offset = max(m.split.side.offset+delta, 0)
	maxOffset := max(len(sidebarSections(m.split.side, m.git, m.turn.usage, sidebarContentW, m.currentTime()))-(m.middleHeight()-2), 0)
	if m.split.side.offset > maxOffset {
		m.split.side.offset = maxOffset
	}
}

func (m *model) handleMouse(msg tea.MouseMsg) tea.Cmd {
	if m.pager.active {
		if msg.Action != tea.MouseActionPress {
			return nil
		}
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.scrollPager(-3)
		case tea.MouseButtonWheelDown:
			m.scrollPager(3)
		}
		return nil
	}
	if !m.split.enabled {
		return nil
	}
	if msg.Action != tea.MouseActionPress {
		return nil
	}
	delta := 0
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		delta = -3
	case tea.MouseButtonWheelDown:
		delta = 3
	default:
		return nil
	}
	if m.sidebarVisible() && msg.X >= m.width-sidebarWidth {
		m.scrollSidebar(delta)
		return nil
	}
	if delta < 0 {
		m.split.viewport.ScrollUp(-delta)
		m.split.autoScroll = false
	} else {
		m.split.viewport.ScrollDown(delta)
		m.split.autoScroll = m.split.viewport.AtBottom()
	}
	return nil
}
