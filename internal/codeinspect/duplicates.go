package codeinspect

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// duplicateLines is the smallest repeated block worth reporting.
const duplicateLines = 8

var (
	stringLiteral = regexp.MustCompile(`"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|` + "`[^`]*`")
	numberLiteral = regexp.MustCompile(`\b\d+(?:\.\d+)?\b`)
)

// normLine is one normalized source line and the original line it came from.
type normLine struct {
	orig int
	text string
}

// windowRef points at one normalized window inside one file.
type windowRef struct {
	file  string
	index int // index into that file's normalized lines
}

// findDuplicates reports repeated normalized blocks of at least
// duplicateLines across or within files. Input keys are repository-relative
// paths; iteration is sorted so the output is deterministic.
func findDuplicates(contents map[string]string) []Duplicate {
	files := make([]string, 0, len(contents))
	for file := range contents {
		files = append(files, file)
	}
	sort.Strings(files)

	normalized := make(map[string][]normLine, len(files))
	for _, file := range files {
		normalized[file] = normalizeLines(contents[file])
	}

	hashes := make(map[uint64][]windowRef)
	for _, file := range files {
		lines := normalized[file]
		for i := 0; i+duplicateLines <= len(lines); i++ {
			h := windowHash(lines[i : i+duplicateLines])
			hashes[h] = append(hashes[h], windowRef{file: file, index: i})
		}
	}

	var duplicates []Duplicate
	reported := make(map[string]bool)
	consumed := make(map[string]int) // file -> first index still available
	for _, file := range files {
		lines := normalized[file]
		for i := 0; i+duplicateLines <= len(lines); i++ {
			if i < consumed[file] {
				continue
			}
			refs := hashes[windowHash(lines[i:i+duplicateLines])]
			if len(refs) < 2 {
				continue
			}
			block := matchEarlier(file, i, lines, refs, normalized, consumed, reported)
			if block == nil {
				continue
			}
			duplicates = append(duplicates, *block)
			consumed[file] = i + block.Lines
			i = consumed[file] - 1
		}
	}
	return duplicates
}

// matchEarlier finds the first earlier occurrence that shares at least
// duplicateLines with the window at lines[start].
func matchEarlier(file string, start int, lines []normLine, refs []windowRef, all map[string][]normLine, consumed map[string]int, reported map[string]bool) *Duplicate {
	for _, ref := range refs {
		if ref.file == file && ref.index == start {
			continue
		}
		if ref.index < consumed[ref.file] {
			continue
		}
		other := all[ref.file]
		if !sameBlock(lines[start:], other[ref.index:], duplicateLines) {
			continue
		}
		length := extendMatch(lines[start:], other[ref.index:])
		dup := Duplicate{
			PathA: ref.file, LineA: other[ref.index].orig,
			PathB: file, LineB: lines[start].orig,
			Lines: length,
		}
		key := fmt.Sprintf("%s:%d:%s:%d", dup.PathA, dup.LineA, dup.PathB, dup.LineB)
		if reported[key] {
			continue
		}
		reported[key] = true
		return &dup
	}
	return nil
}

// sameBlock reports whether the first n lines agree.
func sameBlock(a, b []normLine, n int) bool {
	if len(a) < n || len(b) < n {
		return false
	}
	for i := 0; i < n; i++ {
		if a[i].text != b[i].text {
			return false
		}
	}
	return true
}

// extendMatch counts how many leading normalized lines two slices share.
func extendMatch(a, b []normLine) int {
	n := 0
	for n < len(a) && n < len(b) && a[n].text == b[n].text {
		n++
	}
	return n
}

// windowHash is a rolling polynomial hash over normalized text.
func windowHash(lines []normLine) uint64 {
	const base = 131
	var h uint64
	for _, line := range lines {
		for i := 0; i < len(line.text); i++ {
			h = h*base + uint64(line.text[i])
		}
		h = h*base + 0x7f
	}
	return h
}

// normalizeLines removes blank and comment lines, equalizes literals, and
// collapses runs of whitespace so formatting differences do not hide copies.
func normalizeLines(content string) []normLine {
	var out []normLine
	inBlock := false
	for i, raw := range strings.Split(content, "\n") {
		line := equalizeLiterals(raw)
		line, inBlock = stripComments(line, inBlock)
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			continue
		}
		out = append(out, normLine{orig: i + 1, text: line})
	}
	return out
}

// equalizeLiterals replaces string and number literals with placeholders.
func equalizeLiterals(line string) string {
	line = stringLiteral.ReplaceAllString(line, `"S"`)
	return numberLiteral.ReplaceAllString(line, "N")
}

// stripComments drops line and block comments. inBlock carries block-comment
// state across lines. Shebang and comment-only lines become empty.
func stripComments(line string, inBlock bool) (string, bool) {
	if inBlock {
		idx := strings.Index(line, "*/")
		if idx < 0 {
			return "", true
		}
		line = line[idx+2:]
		inBlock = false
	}
	if idx := strings.Index(line, "/*"); idx >= 0 {
		if end := strings.Index(line[idx:], "*/"); end >= 0 {
			line = line[:idx] + line[idx+end+2:]
		} else {
			line = line[:idx]
			inBlock = true
		}
	}
	for _, marker := range []string{"//", "#"} {
		if idx := strings.Index(line, marker); idx >= 0 {
			line = line[:idx]
		}
	}
	return line, inBlock
}

// duplicateFindings turns duplicates into findings anchored at the later copy.
func duplicateFindings(duplicates []Duplicate) []Finding {
	findings := make([]Finding, 0, len(duplicates))
	for _, dup := range duplicates {
		message := fmt.Sprintf("%d lines duplicate %s:%d", dup.Lines, dup.PathA, dup.LineA)
		if dup.PathA == dup.PathB {
			message = fmt.Sprintf("block repeats %d lines from line %d", dup.Lines, dup.LineA)
		}
		findings = append(findings, findingFor("duplicate", SeverityMedium, dup.PathB, dup.LineB,
			message, "Extract the shared block into one helper and call it from both places.", false))
	}
	return findings
}
