package render

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Sanitize drops escape sequences and control characters: model and tool text
// must not be able to repaint the terminal around a confirmation.
func Sanitize(text string) string {
	text = strings.ReplaceAll(ansi.Strip(text), "\t", "    ")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r < 0x20, r >= 0x7f && r < 0xa0, // C0, DEL, C1
			r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069: // bidi overrides
			return -1
		}
		return r
	}, text)
}
