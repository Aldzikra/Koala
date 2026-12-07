package render

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/cli/theme"
)

const diffContext = 3

// lineDiff shows the changed region between two texts.
// ponytail: one hunk from first to last change; use go-diff if edits far apart
// become noisy.
func LineDiff(before, after string) []string {
	split := func(text string) []string {
		if text == "" {
			return nil
		}
		return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	a, b := split(before), split(after)
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	endA, endB := len(a), len(b)
	for endA > start && endB > start && a[endA-1] == b[endB-1] {
		endA--
		endB--
	}
	var out []string
	for i := max(0, start-diffContext); i < start; i++ {
		out = append(out, diffContextLine(i+1, a[i]))
	}
	for i := start; i < endA; i++ {
		out = append(out, diffDeletedLine(i+1, a[i]))
	}
	for i := start; i < endB; i++ {
		out = append(out, diffAddedLine(i+1, b[i]))
	}
	for i := endB; i < min(endB+diffContext, len(b)); i++ {
		out = append(out, diffContextLine(i+1, b[i]))
	}
	if start == endA && start == endB {
		out = append(out, theme.Styles.Fur.Render("(no line changes)"))
	}
	return out
}

func diffGutter(line int) string {
	return theme.Styles.Fur.Render(fmt.Sprintf("%4d", line)) + theme.Styles.Fur.Render("│")
}

func diffContextLine(line int, text string) string {
	return diffGutter(line) + theme.Styles.Fur.Render(" "+Sanitize(text))
}

func diffAddedLine(line int, text string) string {
	return diffGutter(line) + theme.Styles.LineDiffAdd.Render("+"+Sanitize(text))
}

func diffDeletedLine(line int, text string) string {
	return diffGutter(line) + theme.Styles.LineDiffDel.Render("-"+Sanitize(text))
}

var hunkRangePattern = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

// renderUnifiedDiff renders a unified patch with colored gutters. It keeps the
// hunk headers and content lines and drops file metadata.
func UnifiedDiff(patch string, width int) []string {
	limit := max(width-10, 10)
	oldLine, newLine := 0, 0
	var out []string
	for _, raw := range strings.Split(Sanitize(strings.TrimSuffix(patch, "\n")), "\n") {
		switch {
		case strings.HasPrefix(raw, "@@"):
			if match := hunkRangePattern.FindStringSubmatch(raw); match != nil {
				oldLine = atoi(match[1])
				newLine = atoi(match[2])
			}
			out = append(out, theme.Styles.Bark.Render(ansi.Truncate(raw, limit, "…")))
		case strings.HasPrefix(raw, "+++"), strings.HasPrefix(raw, "---"),
			strings.HasPrefix(raw, "diff --git"), strings.HasPrefix(raw, "index "),
			strings.HasPrefix(raw, "new file mode"), strings.HasPrefix(raw, "deleted file mode"),
			strings.HasPrefix(raw, "similarity index"), strings.HasPrefix(raw, "rename "),
			strings.HasPrefix(raw, `\ No newline`):
			continue
		case strings.HasPrefix(raw, "+"):
			out = append(out, diffGutter(newLine)+theme.Styles.LineDiffAdd.Render(ansi.Truncate(raw, limit, "…")))
			newLine++
		case strings.HasPrefix(raw, "-"):
			out = append(out, diffGutter(oldLine)+theme.Styles.LineDiffDel.Render(ansi.Truncate(raw, limit, "…")))
			oldLine++
		case strings.HasPrefix(raw, " "):
			out = append(out, diffGutter(newLine)+theme.Styles.Fur.Render(" "+ansi.Truncate(strings.TrimPrefix(raw, " "), limit, "…")))
			oldLine++
			newLine++
		}
	}
	return out
}

func atoi(text string) int {
	value := 0
	for _, r := range text {
		if r < '0' || r > '9' {
			break
		}
		value = value*10 + int(r-'0')
	}
	return value
}
