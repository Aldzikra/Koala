// parse.go reads conflict markers. A marker is exactly seven characters at the
// start of a line, so markers quoted in strings or comments are ignored.
package conflict

import (
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/codeinspect"
)

const contextLines = 10

type marker int

const (
	noMarker  marker = iota
	startMark        // <<<<<<<
	baseMark         // |||||||
	midMark          // =======
	endMark          // >>>>>>>
)

func markerOf(line string) marker {
	line = strings.TrimSuffix(line, "\r")
	if len(line) < 7 {
		return noMarker
	}
	rest := line[7:]
	labelled := rest == "" || rest[0] == ' '
	switch line[:7] {
	case "<<<<<<<":
		if labelled {
			return startMark
		}
	case "|||||||":
		if labelled {
			return baseMark
		}
	case "=======":
		if rest == "" {
			return midMark
		}
	case ">>>>>>>":
		if labelled {
			return endMark
		}
	}
	return noMarker
}

// HasMarkers reports whether content still holds a conflict marker. A lone
// ======= is not counted: it is ordinary text, such as a heading underline.
func HasMarkers(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		if m := markerOf(line); m != noMarker && m != midMark {
			return true
		}
	}
	return false
}

func kindOf(content string, s Stages) string {
	switch {
	case strings.ContainsRune(s.Base+s.Ours+s.Theirs+content, 0):
		return KindBinary
	case s.HasOurs && s.HasTheirs && s.HasBase:
		return KindContent
	case s.HasOurs && s.HasTheirs:
		return KindAddAdd
	case s.HasBase && (s.HasOurs || s.HasTheirs):
		return KindDeleteModify
	}
	return KindRename
}

// Parse classifies a conflicted file and reads its blocks.
func Parse(path, content string, stages Stages) (FileConflict, error) {
	fc := FileConflict{Path: path, Kind: kindOf(content, stages), Language: codeinspect.DetectLanguage(path)}
	if !fc.Mergeable() {
		return fc, nil
	}
	lines := strings.Split(content, "\n")
	blocks, err := parseBlocks(lines)
	if err != nil {
		return fc, fmt.Errorf("%s: %w", path, err)
	}
	// A diff3 add/add has an empty base section, but there is no real base.
	if !stages.HasBase {
		for i := range blocks {
			blocks[i].Base, blocks[i].HasBase = nil, false
		}
	} else {
		fillBase(lines, blocks, stages)
	}
	for i := range blocks {
		b := &blocks[i]
		b.Index = i
		b.Context[0] = trimEOL(lines[max(b.StartLine-1-contextLines, 0) : b.StartLine-1])
		b.Context[1] = trimEOL(lines[b.EndLine:min(b.EndLine+contextLines, len(lines))])
	}
	fc.Blocks = blocks
	return fc, nil
}

func trimEOL(lines []string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = strings.TrimSuffix(line, "\r")
	}
	return out
}

type blockParser struct {
	blocks []Block
	// part is the marker that opened the section being read, or noMarker
	// outside a block.
	part marker
}

func parseBlocks(lines []string) ([]Block, error) {
	p := &blockParser{}
	for i, line := range lines {
		if err := p.feed(strings.TrimSuffix(line, "\r"), i+1); err != nil {
			return nil, err
		}
	}
	if p.part != noMarker {
		return nil, fmt.Errorf("line %d: conflict is never closed", p.blocks[len(p.blocks)-1].StartLine)
	}
	return p.blocks, nil
}

func (p *blockParser) feed(line string, number int) error {
	m := markerOf(line)
	if p.part == noMarker {
		if m == startMark {
			p.blocks = append(p.blocks, Block{StartLine: number})
			p.part = startMark
		}
		return nil
	}
	b := &p.blocks[len(p.blocks)-1]
	switch {
	case m == noMarker:
		p.add(b, line)
	case m == baseMark && p.part == startMark:
		p.part, b.HasBase = baseMark, true
	case m == midMark && p.part != midMark:
		p.part = midMark
	case m == endMark && p.part == midMark:
		p.part, b.EndLine = noMarker, number
	default:
		return fmt.Errorf("line %d: unexpected or nested conflict marker", number)
	}
	return nil
}

func (p *blockParser) add(b *Block, line string) {
	switch p.part {
	case startMark:
		b.Ours = append(b.Ours, line)
	case baseMark:
		b.Base = append(b.Base, line)
	default:
		b.Theirs = append(b.Theirs, line)
	}
}
