package tui

import (
	"encoding/json"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
)

// --- transcript ---------------------------------------------------------

type blockKind int

const (
	blockText blockKind = iota
	blockUser
	blockAssistant
	blockToolCall
	blockToolResult
)

type transcriptBlock struct {
	kind   blockKind
	raw    string
	tool   string
	args   json.RawMessage
	failed bool
}

func (b transcriptBlock) render(width int) []string {
	width = max(width, 20)
	switch b.kind {
	case blockUser:
		return userCard(b.raw, width)
	case blockAssistant:
		return assistantCard(b.raw, width)
	case blockToolCall:
		return []string{"", render.ToolCall(b.tool, b.args, width)}
	case blockToolResult:
		return strings.Split(render.ToolResult(b.tool, b.args, b.raw, b.failed, width), "\n")
	default:
		return wrapBlock(b.raw, width)
	}
}

func wrapBlock(text string, width int) []string {
	raw := strings.Split(text, "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		if ansi.StringWidth(line) <= width {
			out = append(out, line)
			continue
		}
		out = append(out, strings.Split(ansi.Wrap(line, width, ""), "\n")...)
	}
	return out
}

// renderAssistant renders raw Markdown at width without the leading blank.
func renderAssistant(raw string, width int) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	md := render.NewMarkdown(width)
	body := md.Write(raw)
	body += md.Flush()
	body = strings.TrimSuffix(body, "\n")
	lines := strings.Split(body, "\n")
	if len(lines) == 0 {
		return nil
	}
	lines[0] = theme.Styles.EarBold.Render("koala ›") + " " + strings.TrimPrefix(lines[0], "  ")
	return lines
}

// Message cards. Each message gets a coloured bar on the left so turns are
// easy to tell apart on any terminal theme; the user's card also gets a
// full-width band. The band only wraps sanitized plain text, so no inner ANSI
// reset can cut it.
var cardMargin = ""

func userCard(raw string, width int) []string {
	inner := max(width-3, 10)
	wrapped := strings.Split(ansi.Wrap(render.Sanitize(raw), inner, ""), "\n")
	pad := func(line string) string {
		return line + strings.Repeat(" ", max(inner-ansi.StringWidth(line), 0))
	}
	out := []string{cardMargin, theme.Styles.UserBar.Render("▌ ") + theme.Styles.UserBand.Bold(true).Foreground(theme.Fur).Render(pad("you"))}
	for _, line := range wrapped {
		out = append(out, theme.Styles.UserBar.Render("▌ ")+theme.Styles.UserBand.Render(pad(line)))
	}
	return out
}

func assistantCard(raw string, width int) []string {
	body := renderAssistant(raw, max(width-2, 10))
	if len(body) == 0 {
		return nil
	}
	// renderAssistant puts "koala ›" on the first line; give it its own row.
	first := strings.TrimPrefix(body[0], theme.Styles.EarBold.Render("koala ›")+" ")
	lines := []string{cardMargin, theme.Styles.Ear.Render("▎ ") + theme.Styles.EarBold.Render("koala")}
	if strings.TrimSpace(ansi.Strip(first)) != "" {
		lines = append(lines, theme.Styles.Ear.Render("▎ ")+first)
	}
	blank := 0
	for _, line := range body[1:] {
		if strings.TrimSpace(ansi.Strip(line)) == "" {
			blank++
			if blank > 1 {
				continue // collapse runs of empty Markdown lines
			}
		} else {
			blank = 0
		}
		lines = append(lines, theme.Styles.Ear.Render("▎ ")+strings.TrimPrefix(line, "  "))
	}
	for len(lines) > 2 && strings.TrimSpace(ansi.Strip(lines[len(lines)-1])) == "▎" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// emit sends a finished block to the inline scrollback or the split
// transcript.
func (m *model) emit(text string) {
	if text == "" {
		return
	}
	if !m.split.enabled {
		m.emitInline(text)
		return
	}
	m.addBlock(transcriptBlock{kind: blockText, raw: text})
}

// emitInline prints and remembers the line for the inline context pager.
func (m *model) emitInline(text string) {
	m.turn.inlineRaw.WriteString(text)
	m.turn.inlineRaw.WriteString("\n")
	m.print(text)
}

func (m *model) emitUser(text string) {
	if !m.split.enabled {
		m.emitInline(render.User(text, m.width))
		return
	}
	m.addBlock(transcriptBlock{kind: blockUser, raw: text})
}

func (m *model) emitToolCall(tool string, args json.RawMessage) {
	if !m.split.enabled {
		m.emitInline("\n" + render.ToolCall(tool, args, m.width))
		return
	}
	m.addBlock(transcriptBlock{kind: blockToolCall, tool: tool, args: args})
}

func (m *model) emitToolResult(tool string, args json.RawMessage, text string, failed bool) {
	if !m.split.enabled {
		m.emitInline(render.ToolResult(tool, args, text, failed, m.width))
		return
	}
	m.addBlock(transcriptBlock{kind: blockToolResult, tool: tool, args: args, raw: text, failed: failed})
}

// appendAnswer updates the streaming assistant block in place so a resize can
// re-render it from the Markdown source.
func (m *model) appendAnswer(text string) {
	if !m.turn.inText {
		m.addBlock(transcriptBlock{kind: blockAssistant, raw: text})
		m.turn.inText = true
	} else if n := len(m.split.transcript); n > 0 && m.split.transcript[n-1].kind == blockAssistant {
		m.split.transcript[n-1].raw += text
		m.syncViewport()
		return
	} else {
		m.addBlock(transcriptBlock{kind: blockAssistant, raw: text})
		m.turn.inText = true
	}
}

func (m *model) finishAnswer() {
	if !m.turn.inText {
		return
	}
	if n := len(m.split.transcript); n > 0 && m.split.transcript[n-1].kind == blockAssistant {
		raw := m.split.transcript[n-1].raw
		m.split.lastAnswer = render.Sanitize(raw)
		width := max(m.split.viewport.Width, 20)
		m.split.lastRendered = strings.Join(renderAssistant(raw, width), "\n")
	}
	m.turn.inText = false
}

func (m *model) addBlock(block transcriptBlock) {
	m.split.transcript = append(m.split.transcript, block)
	m.trimTranscript()
	m.syncViewport()
}

func (m *model) trimTranscript() {
	total := 0
	for _, block := range m.split.transcript {
		total += len(block.render(m.split.viewport.Width))
	}
	for total > maxTranscript && len(m.split.transcript) > 1 {
		total -= len(m.split.transcript[0].render(m.split.viewport.Width))
		m.split.transcript = m.split.transcript[1:]
	}
}

func (m *model) transcriptLines(width int) []string {
	var lines []string
	for _, block := range m.split.transcript {
		lines = append(lines, block.render(width)...)
	}
	return lines
}
