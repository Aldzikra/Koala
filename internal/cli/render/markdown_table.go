package render

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/cli/theme"
)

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
	cells := splitRowCells(trimmed)
	cells = trimOuterPipes(trimmed, cells)
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

func splitRowCells(trimmed string) []string {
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
	return cells
}

func trimOuterPipes(trimmed string, cells []string) []string {
	if strings.HasPrefix(trimmed, "|") && len(cells) > 0 && strings.TrimSpace(cells[0]) == "" {
		cells = cells[1:]
	}
	if strings.HasSuffix(trimmed, "|") && len(cells) > 0 && strings.TrimSpace(cells[len(cells)-1]) == "" {
		cells = cells[:len(cells)-1]
	}
	return cells
}

func (m *Markdown) flushTable(sb *strings.Builder) {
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

func (m *Markdown) renderTable(lines []string) string {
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
		headerCells[i] = theme.Styles.EarBold.Render(inline(cell))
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
	sb.WriteString("  " + theme.Styles.Rim.Render(tableRule("┌", "┬", "┐", widths)) + "\n")
	sb.WriteString(renderTableRow(headerCells, widths, aligns))
	sb.WriteString("  " + theme.Styles.Rim.Render(tableRule("├", "┼", "┤", widths)) + "\n")
	for _, row := range rows {
		sb.WriteString(renderTableRow(row, widths, aligns))
	}
	sb.WriteString("  " + theme.Styles.Rim.Render(tableRule("└", "┴", "┘", widths)) + "\n")
	return sb.String()
}

func (m *Markdown) renderTableList(header []string, rows [][]string) string {
	var sb strings.Builder
	if len(rows) == 0 {
		for _, label := range header {
			if label == "" {
				continue
			}
			sb.WriteString(m.wrap(theme.Styles.EarBold.Render(label+":"), "  ", "  ") + "\n")
		}
		return sb.String()
	}
	for rowIndex, row := range rows {
		if rowIndex > 0 {
			width := max(m.width-2, 10)
			sb.WriteString("  " + theme.Styles.Rim.Render(strings.Repeat("─", width)) + "\n")
		}
		for i, cell := range row {
			if ansi.Strip(cell) == "" {
				continue
			}
			label := "?"
			if i < len(header) && header[i] != "" {
				label = header[i]
			}
			line := theme.Styles.EarBold.Render(label+":") + " " + cell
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
		sb.WriteString(theme.Styles.Rim.Render("│"))
		for i, width := range widths {
			cell := ""
			if line < len(wrapped[i]) {
				cell = wrapped[i][line]
			}
			sb.WriteString(" ")
			sb.WriteString(padTableCell(cell, width, aligns[i]))
			sb.WriteString(" ")
			sb.WriteString(theme.Styles.Rim.Render("│"))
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
