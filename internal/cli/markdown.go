package cli

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	inlinePattern  = regexp.MustCompile("`([^`]+)`|\\*\\*([^*]+)\\*\\*|__([^_]+)__|\\[([^\\]]+)\\]\\(([^)]+)\\)|\\*([^*]+)\\*|_([^_]+)_")
	headingPattern = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	bulletPattern  = regexp.MustCompile(`^(\s*)([-*+]|\d+[.)])\s+(.*)$`)
	quotePattern   = regexp.MustCompile(`^>\s?(.*)$`)
	rulePattern    = regexp.MustCompile(`^\s{0,3}(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,})$`)
)

// markdown renders streamed text line by line.
// ponytail: headings, lists, quotes, fences, inline spans and GFM tables; use
// glamour if nested blocks start to matter.
type markdown struct {
	width     int
	pending   string
	inFence   bool
	fenceLang string
	table     []string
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
		m.writeLine(sanitize(line), &sb)
	}
	return sb.String()
}

// Preview renders the unfinished line without consuming it.
func (m *markdown) Preview() string {
	if len(m.table) > 0 {
		return "  " + furS.Render("rendering table…")
	}
	if m.pending == "" {
		return ""
	}
	preview := *m
	return preview.line(sanitize(m.pending))
}

// Flush renders whatever is left without a trailing newline.
func (m *markdown) Flush() string {
	if m.pending == "" && len(m.table) == 0 {
		return ""
	}
	var sb strings.Builder
	if m.pending != "" {
		line := sanitize(m.pending)
		m.pending = ""
		m.writeLine(line, &sb)
	}
	m.flushTable(&sb)
	return sb.String()
}

// writeLine emits one complete logical line, holding table rows until the
// block ends so the whole grid can be measured.
func (m *markdown) writeLine(line string, sb *strings.Builder) {
	if !m.inFence && isTableLine(line) {
		m.table = append(m.table, line)
		return
	}
	m.flushTable(sb)
	sb.WriteString(m.line(line) + "\n")
}

func (m *markdown) line(line string) string {
	trimmed := strings.TrimSpace(line)
	if marker, ok := fenceMarker(trimmed); ok {
		if m.inFence {
			m.inFence = false
			m.fenceLang = ""
			return "  " + rimS.Render("╰──")
		}
		m.inFence = true
		m.fenceLang = strings.TrimSpace(strings.TrimPrefix(trimmed, marker))
		label := "  " + rimS.Render("╭──")
		if m.fenceLang != "" {
			label += " " + furS.Render(m.fenceLang)
		}
		return label
	}
	if m.inFence {
		// Never wrapped, so code stays copyable.
		body := shadeS.Render(line)
		if strings.EqualFold(m.fenceLang, "diff") {
			body = formatDiffLine(line)
		}
		return "  " + rimS.Render("│ ") + body
	}
	if match := headingPattern.FindStringSubmatch(line); match != nil {
		style := earB
		if len(match[1]) == 1 {
			style = style.Underline(true)
		}
		return m.wrap(style.Render(inline(match[2])), "  ", "  ")
	}
	if rulePattern.MatchString(trimmed) {
		return "  " + rimS.Render(strings.Repeat("─", max(m.width-2, 1)))
	}
	if match := bulletPattern.FindStringSubmatch(line); match != nil {
		mark := match[2]
		if len(mark) == 1 {
			mark = "•"
		}
		prefix := "  " + match[1] + earS.Render(mark) + " "
		rest := strings.Repeat(" ", lipgloss.Width(prefix))
		return m.wrap(inline(match[3]), prefix, rest)
	}
	if match := quotePattern.FindStringSubmatch(trimmed); match != nil {
		bar := "  " + furS.Render("▎ ")
		return m.wrap(shadeI.Render(inline(match[1])), bar, bar)
	}
	return m.wrap(inline(line), "  ", "  ")
}

func (m *markdown) wrap(text, first, rest string) string {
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
			out.WriteString(codeStyle.Render(token[1 : len(token)-1]))
		case strings.HasPrefix(token, "**"):
			out.WriteString(bold.Render(token[2 : len(token)-2]))
		case strings.HasPrefix(token, "__"):
			out.WriteString(bold.Render(token[2 : len(token)-2]))
		case strings.HasPrefix(token, "["):
			body := token[1 : len(token)-1]
			if close := strings.Index(body, "]("); close >= 0 {
				label, url := body[:close], body[close+2:]
				out.WriteString(skyLink.Render(label))
				if url != label {
					out.WriteString(" (" + skyLink.Render(url) + ")")
				}
				break
			}
			out.WriteString(token)
		case strings.HasPrefix(token, "*"):
			out.WriteString(italic.Render(token[1 : len(token)-1]))
		case strings.HasPrefix(token, "_"):
			out.WriteString(italic.Render(token[1 : len(token)-1]))
		default:
			out.WriteString(token)
		}
		last = loc[1]
	}
	out.WriteString(text[last:])
	return out.String()
}

// --- tables ---------------------------------------------------------------

type tableAlign int

const (
	alignLeft tableAlign = iota
	alignRight
	alignCenter
)

func isTableLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "|") {
		return false
	}
	return len(splitTableRow(trimmed)) > 0
}

func isTableSeparator(line string) bool {
	cells := splitTableRow(line)
	if len(cells) == 0 {
		return false
	}
	for _, cell := range cells {
		if !separatorCell.MatchString(cell) {
			return false
		}
	}
	return true
}

// splitTableRow splits a GFM row on pipes that are neither escaped nor inside
// a code span.
func splitTableRow(line string) []string {
	trimmed := strings.TrimSpace(line)
	var cells []string
	var cell strings.Builder
	inCode := false
	for i := 0; i < len(trimmed); i++ {
		char := trimmed[i]
		switch {
		case char == '\\' && i+1 < len(trimmed) && trimmed[i+1] == '|':
			if inCode {
				cell.WriteString(`\|`)
			} else {
				cell.WriteByte('|')
			}
			i++
		case char == '`':
			inCode = !inCode
			cell.WriteByte(char)
		case char == '|' && !inCode:
			cells = append(cells, cell.String())
			cell.Reset()
		default:
			cell.WriteByte(char)
		}
	}
	cells = append(cells, cell.String())
	if strings.HasPrefix(trimmed, "|") && len(cells) > 0 && strings.TrimSpace(cells[0]) == "" {
		cells = cells[1:]
	}
	if strings.HasSuffix(trimmed, "|") && len(cells) > 0 && strings.TrimSpace(cells[len(cells)-1]) == "" {
		cells = cells[:len(cells)-1]
	}
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

func (m *markdown) flushTable(sb *strings.Builder) {
	if len(m.table) == 0 {
		return
	}
	lines := m.table
	m.table = nil
	if len(lines) < 2 || !isTableSeparator(lines[1]) {
		for _, line := range lines {
			sb.WriteString(m.line(line) + "\n")
		}
		return
	}
	sb.WriteString(m.renderTable(lines))
}

func (m *markdown) renderTable(lines []string) string {
	header := splitTableRow(lines[0])
	separator := splitTableRow(lines[1])
	columns := max(len(header), len(separator))
	if columns == 0 {
		return ""
	}
	header = resizeRow(header, columns)
	separator = resizeRow(separator, columns)

	aligns := make([]tableAlign, columns)
	for i, cell := range separator {
		aligns[i] = tableCellAlign(cell)
	}

	headerCells := make([]string, columns)
	widths := make([]int, columns)
	for i, cell := range header {
		headerCells[i] = earB.Render(inline(cell))
		widths[i] = lipgloss.Width(headerCells[i])
	}
	rows := make([][]string, 0, len(lines)-2)
	for _, line := range lines[2:] {
		cells := resizeRow(splitTableRow(line), columns)
		for i, cell := range cells {
			cells[i] = inline(cell)
			widths[i] = max(widths[i], lipgloss.Width(cells[i]))
		}
		rows = append(rows, cells)
	}

	available := max(m.width-2, 20)
	total := tableWidth(widths)
	for total > available {
		widest := widestShrinkable(widths)
		if widest < 0 {
			break
		}
		widths[widest]--
		total--
	}
	if total > available {
		return m.renderTableList(header, rows)
	}

	var sb strings.Builder
	sb.WriteString("  " + rimS.Render(tableRule("┌", "┬", "┐", widths)) + "\n")
	sb.WriteString(renderTableRow(headerCells, widths, aligns))
	sb.WriteString("  " + rimS.Render(tableRule("├", "┼", "┤", widths)) + "\n")
	for _, row := range rows {
		sb.WriteString(renderTableRow(row, widths, aligns))
	}
	sb.WriteString("  " + rimS.Render(tableRule("└", "┴", "┘", widths)) + "\n")
	return sb.String()
}

func (m *markdown) renderTableList(header []string, rows [][]string) string {
	var sb strings.Builder
	if len(rows) == 0 {
		for _, label := range header {
			if label == "" {
				continue
			}
			sb.WriteString(m.wrap(earB.Render(label+":"), "  ", "  ") + "\n")
		}
		return sb.String()
	}
	for rowIndex, row := range rows {
		if rowIndex > 0 {
			width := max(m.width-2, 10)
			sb.WriteString("  " + rimS.Render(strings.Repeat("─", width)) + "\n")
		}
		for i, cell := range row {
			if ansi.Strip(cell) == "" {
				continue
			}
			label := "?"
			if i < len(header) && header[i] != "" {
				label = header[i]
			}
			line := earB.Render(label+":") + " " + cell
			sb.WriteString(m.wrap(line, "  ", "  ") + "\n")
		}
	}
	return sb.String()
}

func resizeRow(cells []string, columns int) []string {
	if len(cells) < columns {
		cells = append(cells, make([]string, columns-len(cells))...)
	}
	return cells[:columns]
}

func tableCellAlign(cell string) tableAlign {
	left := strings.HasPrefix(cell, ":")
	right := strings.HasSuffix(cell, ":")
	switch {
	case left && right:
		return alignCenter
	case right:
		return alignRight
	}
	return alignLeft
}

func tableWidth(widths []int) int {
	total := 3*len(widths) + 1
	for _, width := range widths {
		total += width
	}
	return total
}

func widestShrinkable(widths []int) int {
	index := -1
	for i, width := range widths {
		if width <= 6 {
			continue
		}
		if index < 0 || width > widths[index] {
			index = i
		}
	}
	return index
}

func tableRule(left, middle, right string, widths []int) string {
	var sb strings.Builder
	sb.WriteString(left)
	for i, width := range widths {
		if i > 0 {
			sb.WriteString(middle)
		}
		sb.WriteString(strings.Repeat("─", width+2))
	}
	sb.WriteString(right)
	return sb.String()
}

func renderTableRow(cells []string, widths []int, aligns []tableAlign) string {
	wrapped := make([][]string, len(cells))
	height := 1
	for i, cell := range cells {
		width := max(widths[i], 1)
		wrapped[i] = strings.Split(ansi.Wrap(cell, width, ""), "\n")
		height = max(height, len(wrapped[i]))
	}

	var sb strings.Builder
	sb.WriteString("  ")
	for line := 0; line < height; line++ {
		if line > 0 {
			sb.WriteString("\n  ")
		}
		sb.WriteString(rimS.Render("│"))
		for i, width := range widths {
			cell := ""
			if line < len(wrapped[i]) {
				cell = wrapped[i][line]
			}
			sb.WriteString(" ")
			sb.WriteString(padTableCell(cell, width, aligns[i]))
			sb.WriteString(" ")
			sb.WriteString(rimS.Render("│"))
		}
	}
	sb.WriteString("\n")
	return sb.String()
}

func padTableCell(cell string, width int, align tableAlign) string {
	gap := width - lipgloss.Width(cell)
	if gap <= 0 {
		return cell
	}
	switch align {
	case alignRight:
		return strings.Repeat(" ", gap) + cell
	case alignCenter:
		left := gap / 2
		return strings.Repeat(" ", left) + cell + strings.Repeat(" ", gap-left)
	}
	return cell + strings.Repeat(" ", gap)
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
