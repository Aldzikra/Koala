package cli

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	inlinePattern  = regexp.MustCompile("`([^`]+)`|\\*\\*([^*]+)\\*\\*")
	headingPattern = regexp.MustCompile(`^#{1,6}\s+(.*)$`)
	bulletPattern  = regexp.MustCompile(`^(\s*)([-*+]|\d+[.)])\s+(.*)$`)
)

// markdown renders streamed text line by line.
// ponytail: headings, lists, quotes, fences, bold and code only; use glamour if
// tables or nested blocks start to matter.
type markdown struct {
	width   int
	pending string
	inFence bool
}

// Write returns the lines completed by text, rendered.
func (m *markdown) Write(text string) string {
	m.pending += text
	end := strings.LastIndexByte(m.pending, '\n')
	if end < 0 {
		return ""
	}
	complete := m.pending[:end]
	m.pending = m.pending[end+1:]

	var sb strings.Builder
	for _, line := range strings.Split(complete, "\n") {
		sb.WriteString(m.line(sanitize(line)) + "\n")
	}
	return sb.String()
}

// Preview renders the unfinished line without consuming it.
func (m *markdown) Preview() string {
	if m.pending == "" {
		return ""
	}
	preview := *m
	return preview.line(sanitize(m.pending))
}

// Flush renders whatever is left without a trailing newline.
func (m *markdown) Flush() string {
	if m.pending == "" {
		return ""
	}
	return m.Write("\n")
}

func (m *markdown) line(line string) string {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "```") {
		m.inFence = !m.inFence
		label := "╰──"
		if m.inFence {
			label = "╭── " + strings.TrimPrefix(trimmed, "```")
		}
		return "  " + mutedS.Render(label)
	}
	if m.inFence {
		// Never wrapped, so code stays copyable.
		return "  " + mutedS.Render("│ ") + tealS.Render(line)
	}
	if match := headingPattern.FindStringSubmatch(line); match != nil {
		return m.wrap(brassB.Render(match[1]), "  ", "  ")
	}
	if match := bulletPattern.FindStringSubmatch(line); match != nil {
		mark := match[2]
		if len(mark) == 1 {
			mark = "•"
		}
		first := "  " + match[1] + mark + " "
		rest := strings.Repeat(" ", lipgloss.Width(first))
		return m.wrap(inline(match[3]), "  "+match[1]+tealS.Render(mark)+" ", rest)
	}
	if quote, ok := strings.CutPrefix(trimmed, "> "); ok {
		bar := "  " + mutedS.Render("▎ ")
		return m.wrap(mutedS.Render(quote), bar, bar)
	}
	return m.wrap(inline(line), "  ", "  ")
}

func (m *markdown) wrap(text, first, rest string) string {
	width := max(m.width-lipgloss.Width(first)-1, 20)
	return first + strings.ReplaceAll(ansi.Wrap(text, width, ""), "\n", "\n"+rest)
}

func inline(text string) string {
	return inlinePattern.ReplaceAllStringFunc(text, func(match string) string {
		if strings.HasPrefix(match, "`") {
			return tealS.Render(strings.Trim(match, "`"))
		}
		return bold.Render(strings.Trim(match, "*"))
	})
}

// sanitize drops escape sequences and control characters: model and tool text
// must not be able to repaint the terminal around a confirmation.
func sanitize(text string) string {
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
