package render

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/cli/theme"
)

var (
	inlinePattern  = regexp.MustCompile("`([^`]+)`|\\*\\*([^*]+)\\*\\*|__([^_]+)__|\\[([^\\]]+)\\]\\(([^)]+)\\)|\\*([^*]+)\\*|_([^_]+)_")
	headingPattern = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	bulletPattern  = regexp.MustCompile(`^(\s*)([-*+]|\d+[.)])\s+(.*)$`)
	quotePattern   = regexp.MustCompile(`^>\s?(.*)$`)
	rulePattern    = regexp.MustCompile(`^\s{0,3}(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,})$`)
)

// Markdown renders streamed text line by line.
// ponytail: headings, lists, quotes, fences, inline spans and GFM tables; use
// glamour if nested blocks start to matter.
type Markdown struct {
	width     int
	pending   string
	inFence   bool
	fenceLang string
	table     []string
}

// NewMarkdown builds a renderer for the given terminal width.
func NewMarkdown(width int) *Markdown { return &Markdown{width: width} }

// SetWidth changes the wrap width used for later writes.
func (m *Markdown) SetWidth(width int) { m.width = width }

// Write returns the lines completed by text, rendered.
func (m *Markdown) Write(text string) string {
	m.pending += text
	end := strings.LastIndexByte(m.pending, '\n')
	if end < 0 {
		return ""
	}
	complete := m.pending[:end]
	m.pending = m.pending[end+1:]

	var sb strings.Builder
	for _, line := range strings.Split(complete, "\n") {
		m.writeLine(Sanitize(line), &sb)
	}
	return sb.String()
}

// Preview renders the unfinished line without consuming it.
func (m *Markdown) Preview() string {
	if len(m.table) > 0 {
		return "  " + theme.Styles.Fur.Render("rendering table…")
	}
	if m.pending == "" {
		return ""
	}
	preview := *m
	return preview.line(Sanitize(m.pending))
}

// Flush renders whatever is left without a trailing newline.
func (m *Markdown) Flush() string {
	if m.pending == "" && len(m.table) == 0 {
		return ""
	}
	var sb strings.Builder
	if m.pending != "" {
		line := Sanitize(m.pending)
		m.pending = ""
		m.writeLine(line, &sb)
	}
	m.flushTable(&sb)
	return sb.String()
}

// writeLine emits one complete logical line, holding table rows until the
// block ends so the whole grid can be measured.
func (m *Markdown) writeLine(line string, sb *strings.Builder) {
	if !m.inFence && isTableLine(line) {
		m.table = append(m.table, line)
		return
	}
	m.flushTable(sb)
	sb.WriteString(m.line(line) + "\n")
}

func (m *Markdown) line(line string) string {
	trimmed := strings.TrimSpace(line)
	if marker, ok := fenceMarker(trimmed); ok {
		if m.inFence {
			m.inFence = false
			m.fenceLang = ""
			return "  " + theme.Styles.Rim.Render("╰──")
		}
		m.inFence = true
		m.fenceLang = strings.TrimSpace(strings.TrimPrefix(trimmed, marker))
		label := "  " + theme.Styles.Rim.Render("╭──")
		if m.fenceLang != "" {
			label += " " + theme.Styles.Fur.Render(m.fenceLang)
		}
		return label
	}
	if m.inFence {
		// Never wrapped, so code stays copyable.
		body := theme.Styles.Shade.Render(line)
		if strings.EqualFold(m.fenceLang, "diff") {
			body = formatDiffLine(line)
		}
		return "  " + theme.Styles.Rim.Render("│ ") + body
	}
	if match := headingPattern.FindStringSubmatch(line); match != nil {
		style := theme.Styles.EarBold
		if len(match[1]) == 1 {
			style = style.Underline(true)
		}
		return m.wrap(style.Render(inline(match[2])), "  ", "  ")
	}
	if rulePattern.MatchString(trimmed) {
		return "  " + theme.Styles.Rim.Render(strings.Repeat("─", max(m.width-2, 1)))
	}
	if match := bulletPattern.FindStringSubmatch(line); match != nil {
		mark := match[2]
		if len(mark) == 1 {
			mark = "•"
		}
		prefix := "  " + match[1] + theme.Styles.Ear.Render(mark) + " "
		rest := strings.Repeat(" ", lipgloss.Width(prefix))
		return m.wrap(inline(match[3]), prefix, rest)
	}
	if match := quotePattern.FindStringSubmatch(trimmed); match != nil {
		bar := "  " + theme.Styles.Fur.Render("▎ ")
		return m.wrap(theme.Styles.ShadeItalic.Render(inline(match[1])), bar, bar)
	}
	return m.wrap(inline(line), "  ", "  ")
}

func (m *Markdown) wrap(text, first, rest string) string {
	width := max(m.width-lipgloss.Width(first)-1, 20)
	return first + strings.ReplaceAll(ansi.Wrap(text, width, ""), "\n", "\n"+rest)
}

func fenceMarker(trimmed string) (string, bool) {
	switch {
	case strings.HasPrefix(trimmed, "```"):
		return "```", true
	case strings.HasPrefix(trimmed, "~~~"):
		return "~~~", true
	}
	return "", false
}

func inline(text string) string {
	var out strings.Builder
	last := 0
	for _, loc := range inlinePattern.FindAllStringSubmatchIndex(text, -1) {
		out.WriteString(text[last:loc[0]])
		token := text[loc[0]:loc[1]]
		switch {
		case strings.HasPrefix(token, "`"):
			out.WriteString(theme.Styles.Code.Render(token[1 : len(token)-1]))
		case strings.HasPrefix(token, "**"):
			out.WriteString(theme.Styles.Bold.Render(token[2 : len(token)-2]))
		case strings.HasPrefix(token, "__"):
			out.WriteString(theme.Styles.Bold.Render(token[2 : len(token)-2]))
		case strings.HasPrefix(token, "["):
			body := token[1 : len(token)-1]
			if close := strings.Index(body, "]("); close >= 0 {
				label, url := body[:close], body[close+2:]
				out.WriteString(theme.Styles.SkyLink.Render(label))
				if url != label {
					out.WriteString(" (" + theme.Styles.SkyLink.Render(url) + ")")
				}
				break
			}
			out.WriteString(token)
		case strings.HasPrefix(token, "*"):
			out.WriteString(theme.Styles.Italic.Render(token[1 : len(token)-1]))
		case strings.HasPrefix(token, "_"):
			out.WriteString(theme.Styles.Italic.Render(token[1 : len(token)-1]))
		default:
			out.WriteString(token)
		}
		last = loc[1]
	}
	out.WriteString(text[last:])
	return out.String()
}
