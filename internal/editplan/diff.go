package editplan

import (
	"fmt"
	"strings"
)

// diffContext is the number of unchanged lines shown around a change.
const diffContext = 3

// maxDiffCells caps the LCS table; larger files fall back to one replaced
// block so a preview cannot allocate unbounded memory.
const maxDiffCells = 4_000_000

type diffOp struct {
	kind  byte // ' ', '-', or '+'
	text  string
	oldNo int
	newNo int
}

// Unified renders a unified diff with a/ and b/ headers. It returns an empty
// string when the text did not change.
func Unified(path, before, after string) string {
	if before == after {
		return ""
	}
	a, b := splitLines(before), splitLines(after)
	ops := diffOps(a, b)

	var out strings.Builder
	fmt.Fprintf(&out, "--- a/%s\n+++ b/%s\n", path, path)
	for _, hunk := range hunks(ops) {
		writeHunk(&out, ops[hunk[0]:hunk[1]])
	}
	return out.String()
}

// Stats counts added and removed lines between two texts.
func Stats(before, after string) (added, removed int) {
	if before == after {
		return 0, 0
	}
	for _, op := range diffOps(splitLines(before), splitLines(after)) {
		switch op.kind {
		case '+':
			added++
		case '-':
			removed++
		}
	}
	return added, removed
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return []string{""}
	}
	return strings.Split(text, "\n")
}

// diffOps computes one edit script. The table is bounded; when a file is too
// large the whole text is replaced in one hunk.
func diffOps(a, b []string) []diffOp {
	if len(a)*len(b) > maxDiffCells {
		return replaceAll(a, b)
	}
	lcs := make([][]int32, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int32, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}

	ops := make([]diffOp, 0, len(a)+len(b))
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			ops = append(ops, diffOp{kind: ' ', text: a[i], oldNo: i + 1, newNo: j + 1})
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			ops = append(ops, diffOp{kind: '-', text: a[i], oldNo: i + 1, newNo: j + 1})
			i++
		default:
			ops = append(ops, diffOp{kind: '+', text: b[j], oldNo: i + 1, newNo: j + 1})
			j++
		}
	}
	for ; i < len(a); i++ {
		ops = append(ops, diffOp{kind: '-', text: a[i], oldNo: i + 1, newNo: j + 1})
	}
	for ; j < len(b); j++ {
		ops = append(ops, diffOp{kind: '+', text: b[j], oldNo: i + 1, newNo: j + 1})
	}
	return ops
}

func replaceAll(a, b []string) []diffOp {
	ops := make([]diffOp, 0, len(a)+len(b))
	for i, line := range a {
		ops = append(ops, diffOp{kind: '-', text: line, oldNo: i + 1, newNo: 1})
	}
	for j, line := range b {
		ops = append(ops, diffOp{kind: '+', text: line, oldNo: len(a) + 1, newNo: j + 1})
	}
	return ops
}

// hunks groups changed lines with surrounding context. Each pair is a
// half-open [start,end) range over ops.
func hunks(ops []diffOp) [][2]int {
	var ranges [][2]int
	for i, op := range ops {
		if op.kind == ' ' {
			continue
		}
		start, end := max(0, i-diffContext), min(len(ops), i+diffContext+1)
		if len(ranges) > 0 && start <= ranges[len(ranges)-1][1] {
			if end > ranges[len(ranges)-1][1] {
				ranges[len(ranges)-1][1] = end
			}
			continue
		}
		ranges = append(ranges, [2]int{start, end})
	}
	return ranges
}

func writeHunk(out *strings.Builder, ops []diffOp) {
	oldStart, newStart := ops[0].oldNo, ops[0].newNo
	oldCount, newCount := 0, 0
	for _, op := range ops {
		switch op.kind {
		case ' ':
			oldCount++
			newCount++
		case '-':
			oldCount++
		case '+':
			newCount++
		}
	}
	if oldCount == 0 && oldStart > 0 {
		oldStart--
	}
	if newCount == 0 && newStart > 0 {
		newStart--
	}
	fmt.Fprintf(out, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
	for _, op := range ops {
		fmt.Fprintf(out, "%c%s\n", op.kind, op.text)
	}
}
