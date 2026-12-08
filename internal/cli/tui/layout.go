package tui

import (
	"strings"
)

const (
	splitMinWidth   = 100
	maxTranscript   = 5000
	sidebarContentW = sidebarWidth - 4 // two border cells and one column of padding per side
)

type layoutMode int

const (
	layoutInline layoutMode = iota
	layoutSplit
)

func (l layoutMode) String() string {
	if l == layoutSplit {
		return "split"
	}
	return "inline"
}

// resolveLayout turns ui.layout into a concrete layout. The second return is
// true when an explicit split request cannot be honoured because stdout is not
// a terminal.
func resolveLayout(mode string, tty bool, width int) (layoutMode, bool) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "inline":
		return layoutInline, false
	case "split":
		if !tty {
			return layoutInline, true
		}
		return layoutSplit, false
	default:
		if tty && width >= splitMinWidth {
			return layoutSplit, false
		}
		return layoutInline, false
	}
}

// ResolveLayout is the public form of resolveLayout for tests.
func ResolveLayout(mode string, tty bool, width int) (string, bool) {
	layout, warn := resolveLayout(mode, tty, width)
	return layout.String(), warn
}

// SplitViewportSize returns the conversation viewport width and height for a
// terminal of totalWidth x totalHeight.
func SplitViewportSize(totalWidth, totalHeight, inputHeight, footerHeight int, sidebar bool) (int, int) {
	// status bar (1) + input box borders (2) sit outside the middle area.
	middle := totalHeight - 3 - max(inputHeight, 1) - max(footerHeight, 1)
	if middle < 3 {
		middle = 3
	}
	width := totalWidth - 4
	if SidebarVisible(totalWidth, sidebar) {
		width -= sidebarWidth
	}
	return max(width, 10), max(middle-2, 1)
}

// SidebarVisible reports whether the sidebar fits in the terminal.
func SidebarVisible(totalWidth int, toggled bool) bool {
	return toggled && totalWidth >= splitMinWidth
}

func (m *model) sidebarVisible() bool {
	return SidebarVisible(m.width, m.split.sidebar)
}

func (m *model) footerHeight() int {
	switch {
	case m.search.active:
		return 1
	case len(m.menu.items) > 0:
		return min(len(m.menu.items), maxMenuRows)
	case m.menu.showHelp:
		return len(shortcuts)
	}
	return 1
}

func (m *model) middleHeight() int {
	middle := m.height - 3 - max(m.input.Height(), 1) - m.footerHeight()
	return max(middle, 3)
}
