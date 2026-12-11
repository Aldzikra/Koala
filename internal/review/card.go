// card.go is what the submit approval card shows.
package review

// CardItem is one comment with the diff lines around it.
type CardItem struct {
	Path     string
	Line     int
	Side     string
	Severity string
	Body     string
	Snippet  []Line
}

// Card summarises a review before it is submitted.
type Card struct {
	Number  int
	Event   string
	Summary string
	Counts  string
	Items   []CardItem
}

// Snippet returns the commented lines with one line of context each side.
func Snippet(hunks []Hunk, c Comment) []Line {
	first := c.Line
	if c.StartLine > 0 {
		first = c.StartLine
	}
	at := func(line Line, n int) bool {
		if c.Side == SideLeft {
			return line.Left == n
		}
		return line.Right == n
	}
	for _, hunk := range hunks {
		if hunk.Path != c.Path {
			continue
		}
		start := -1
		for i, line := range hunk.Lines {
			if at(line, first) {
				start = i
			}
			if start >= 0 && at(line, c.Line) {
				return hunk.Lines[max(start-1, 0):min(i+2, len(hunk.Lines))]
			}
		}
	}
	return nil
}
