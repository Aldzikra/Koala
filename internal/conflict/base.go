// base.go recovers the base of a block when the markers do not carry it, as
// with the default conflictStyle=merge.
package conflict

import (
	"slices"
	"strings"
)

// fillBase finds each block's base in the index stages. The lines around a
// block must occur exactly once in all three versions, and what they enclose
// in "ours" and "theirs" must be the block itself. Only then is the same span
// of the base trusted.
func fillBase(lines []string, blocks []Block, stages Stages) {
	version := func(body string) []string { return trimEOL(strings.Split(body, "\n")) }
	base, ours, theirs := version(stages.Base), version(stages.Ours), version(stages.Theirs)
	all := trimEOL(lines)
	for i := range blocks {
		b := &blocks[i]
		if b.HasBase {
			continue
		}
		from, to := 0, len(all)
		if i > 0 {
			from = blocks[i-1].EndLine
		}
		if i < len(blocks)-1 {
			to = blocks[i+1].StartLine - 1
		}
		around := anchors{
			before: all[from : b.StartLine-1], after: all[b.EndLine:to],
			first: i == 0, last: i == len(blocks)-1,
		}
		mine, ok := around.span(ours)
		other, found := around.span(theirs)
		if !ok || !found || !slices.Equal(mine, b.Ours) || !slices.Equal(other, b.Theirs) {
			continue
		}
		if span, ok := around.span(base); ok {
			b.Base, b.HasBase = span, true
		}
	}
}

// anchors are the unconflicted lines next to a block. first and last say that
// they reach the start or the end of the file.
type anchors struct {
	before, after []string
	first, last   bool
}

// span returns the lines of version between the two anchors.
func (a anchors) span(version []string) ([]string, bool) {
	start, end := 0, len(version)
	if len(a.before) > 0 {
		at, size, ok := unique(version, len(a.before), func(n int) []string { return a.before[len(a.before)-n:] })
		if !ok {
			return nil, false
		}
		start = at + size
	} else if !a.first {
		return nil, false
	}
	if len(a.after) > 0 {
		at, _, ok := unique(version, len(a.after), func(n int) []string { return a.after[:n] })
		if !ok {
			return nil, false
		}
		end = at
	} else if !a.last {
		return nil, false
	}
	if end < start {
		return nil, false
	}
	return slices.Clone(version[start:end]), true
}

// unique grows an anchor until it occurs exactly once.
func unique(version []string, limit int, anchor func(int) []string) (int, int, bool) {
	for size := 1; size <= limit; size++ {
		want := anchor(size)
		found, count := 0, 0
		for i := 0; i+size <= len(version) && count < 2; i++ {
			if slices.Equal(version[i:i+size], want) {
				found, count = i, count+1
			}
		}
		if count < 2 {
			return found, size, count == 1
		}
	}
	return 0, 0, false
}
