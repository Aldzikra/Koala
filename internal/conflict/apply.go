// apply.go turns resolutions into the final file.
package conflict

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// AutoResolvable resolves a block only when no judgement is needed: both sides
// agree, one side did not change the base, or they differ only in trailing
// whitespace. A block whose base is unknown is never resolved.
func AutoResolvable(b Block) (Resolution, bool) {
	pick := func(strategy, why string) (Resolution, bool) {
		return Resolution{BlockIndex: b.Index, Strategy: strategy, Rationale: why}, true
	}
	trimmed := func(line string) string { return strings.TrimRight(line, " \t") }
	switch {
	case !b.HasBase:
		return Resolution{}, false
	case slices.Equal(b.Ours, b.Theirs):
		return pick(Ours, "both sides made the same change")
	case slices.Equal(b.Ours, b.Base):
		return pick(Theirs, "only their side changed the base")
	case slices.Equal(b.Theirs, b.Base):
		return pick(Ours, "only our side changed the base")
	case slices.EqualFunc(b.Ours, b.Theirs, func(a, c string) bool { return trimmed(a) == trimmed(c) }):
		return pick(Ours, "the sides differ only in trailing whitespace")
	}
	return Resolution{}, false
}

// Lines returns what a resolution puts in place of the block.
func (b Block) Lines(r Resolution) ([]string, error) {
	switch r.Strategy {
	case Ours:
		return b.Ours, nil
	case Theirs:
		return b.Theirs, nil
	case BothOursFirst:
		return slices.Concat(b.Ours, b.Theirs), nil
	case BothTheirFirst:
		return slices.Concat(b.Theirs, b.Ours), nil
	case Custom:
		for _, line := range r.Lines {
			if markerOf(line) != noMarker {
				return nil, errors.New("custom lines still hold a conflict marker")
			}
			if strings.Contains(line, "\n") {
				return nil, errors.New("each custom line must be a single line")
			}
		}
		return trimEOL(r.Lines), nil
	}
	return nil, fmt.Errorf("unknown strategy %q", r.Strategy)
}

// Apply resolves every block. Each needs exactly one resolution, and the
// result must be free of markers.
func Apply(fc FileConflict, original string, res []Resolution) (string, error) {
	if len(res) != len(fc.Blocks) {
		return "", fmt.Errorf("%s has %d blocks but %d resolutions", fc.Path, len(fc.Blocks), len(res))
	}
	out, err := ApplyPartial(fc, original, res)
	if err != nil {
		return "", err
	}
	if HasMarkers(out) {
		return "", fmt.Errorf("%s would still contain conflict markers", fc.Path)
	}
	return out, nil
}

// ApplyPartial resolves the given blocks and leaves the rest as they are.
func ApplyPartial(fc FileConflict, original string, res []Resolution) (string, error) {
	byBlock := make(map[int]Resolution, len(res))
	for _, r := range res {
		if r.BlockIndex < 0 || r.BlockIndex >= len(fc.Blocks) {
			return "", fmt.Errorf("%s has no block %d", fc.Path, r.BlockIndex)
		}
		if _, ok := byBlock[r.BlockIndex]; ok {
			return "", fmt.Errorf("%s: block %d is resolved twice", fc.Path, r.BlockIndex)
		}
		byBlock[r.BlockIndex] = r
	}
	lines := strings.Split(original, "\n")
	var out []string
	done := 0
	for _, b := range fc.Blocks {
		r, ok := byBlock[b.Index]
		if !ok {
			continue
		}
		if b.StartLine <= done || b.EndLine > len(lines) || markerOf(lines[b.StartLine-1]) != startMark {
			return "", fmt.Errorf("%s changed since it was read", fc.Path)
		}
		replacement, err := b.Lines(r)
		if err != nil {
			return "", fmt.Errorf("%s block %d: %w", fc.Path, b.Index, err)
		}
		eol := ""
		if strings.HasSuffix(lines[b.StartLine-1], "\r") {
			eol = "\r"
		}
		out = append(out, lines[done:b.StartLine-1]...)
		for _, line := range replacement {
			out = append(out, line+eol)
		}
		done = b.EndLine
	}
	return strings.Join(append(out, lines[done:]...), "\n"), nil
}
