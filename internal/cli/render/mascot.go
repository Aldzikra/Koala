package render

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// mascotPixels is drawn with half blocks, two pixel rows per terminal row.
var mascotPixels = []string{
	".DGGD........DGGD.",
	"DGPPGDGGGGGGDGPPGD",
	"GPPPPGGGGGGGGPPPPG",
	"GPPPGGGGGGGGGGPPPG",
	"DGGGGEWGGGGEWGGGGD",
	".DDGGEEGNNGEEGGDD.",
	"...GGGGNNNNGGGG...",
	"...GLLLNSNNLLLG...",
	"...DGLLNNNNLLGD...",
	"....DDLLLLLLDD....",
}

var mascotColors = map[byte]lipgloss.Color{
	'G': "#9AA5B1", // fur
	'D': "#7C8794", // shaded fur
	'L': "#D5DBE1", // muzzle
	'P': "#E8A0A8", // inner ear
	'E': "#14181D", // eye
	'W': "#FFFFFF", // glint
	'N': "#2B2F36", // nose
	'S': "#4A515B", // nose shine
}

// Mascot returns the koala as terminal rows of equal width.
func Mascot() []string {
	if lipgloss.ColorProfile() == termenv.Ascii {
		// Without color the pixels would be one solid blob.
		return []string{"ʕ•ᴥ•ʔ"}
	}
	rows := make([]string, 0, len(mascotPixels)/2)
	for y := 0; y+1 < len(mascotPixels); y += 2 {
		var sb strings.Builder
		for x := range mascotPixels[y] {
			top, hasTop := mascotColors[mascotPixels[y][x]]
			bottom, hasBottom := mascotColors[mascotPixels[y+1][x]]
			style := lipgloss.NewStyle()
			switch {
			case hasTop && hasBottom:
				sb.WriteString(style.Foreground(top).Background(bottom).Render("▀"))
			case hasTop:
				sb.WriteString(style.Foreground(top).Render("▀"))
			case hasBottom:
				sb.WriteString(style.Foreground(bottom).Render("▄"))
			default:
				sb.WriteString(" ")
			}
		}
		rows = append(rows, sb.String())
	}
	return rows
}
