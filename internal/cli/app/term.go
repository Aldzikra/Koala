package app

import (
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"
)

// IsTerminal reports whether stdout is a terminal.
func IsTerminal() bool { return term.IsTerminal(os.Stdout.Fd()) }

// IsInteractive reports whether both stdin and stdout are terminals.
func IsInteractive() bool { return IsTerminal() && term.IsTerminal(os.Stdin.Fd()) }

// TermWidth returns the terminal width, or 80 when it cannot be measured.
func TermWidth() int {
	if width, _, err := term.GetSize(os.Stdout.Fd()); err == nil && width > 20 {
		return width
	}
	return 80
}

// ClearTerminal starts on an empty screen. The old content is scrolled up
// rather than erased, so it stays in the scrollback.
func ClearTerminal() {
	if _, height, err := term.GetSize(os.Stdout.Fd()); err == nil {
		fmt.Print(strings.Repeat("\n", max(height-1, 0)) + "\x1b[H\x1b[2J")
	}
}
