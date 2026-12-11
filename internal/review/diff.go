// diff.go splits a unified diff into files and hunks with line numbers.
package review

import (
	"regexp"
	"strconv"
	"strings"
)

type fileDiff struct {
	path   string
	binary bool
	hunks  []Hunk
}

func (f fileDiff) changed() int {
	count := 0
	for _, hunk := range f.hunks {
		for _, line := range hunk.Lines {
			if line.Kind != ' ' {
				count++
			}
		}
	}
	return count
}

var hunkPattern = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

type diffParser struct {
	files []fileDiff
	// left and right are the next line numbers; the remaining counts say
	// when a hunk ends, so content such as "+++ x" is not read as a header.
	left, right         int
	leftRest, rightRest int
}

func parseDiff(diff string) []fileDiff {
	p := &diffParser{}
	for _, line := range strings.Split(diff, "\n") {
		if p.leftRest > 0 || p.rightRest > 0 {
			p.body(line)
			continue
		}
		p.header(line)
	}
	return p.files
}

func (p *diffParser) current() *fileDiff {
	if len(p.files) == 0 {
		return nil
	}
	return &p.files[len(p.files)-1]
}

func (p *diffParser) header(line string) {
	if rest, ok := strings.CutPrefix(line, "diff --git "); ok {
		p.files = append(p.files, fileDiff{path: gitHeaderPath(rest)})
		return
	}
	file := p.current()
	if file == nil {
		return
	}
	switch {
	case strings.HasPrefix(line, "+++ "):
		if name := diffPath(line[4:], "b/"); name != "" {
			file.path = name
		}
	case strings.HasPrefix(line, "rename to "):
		file.path = unquote(line[len("rename to "):])
	case strings.HasPrefix(line, "Binary files "), strings.HasPrefix(line, "GIT binary patch"):
		file.binary = true
	case strings.HasPrefix(line, "@@"):
		p.startHunk(file, line)
	}
}

func (p *diffParser) startHunk(file *fileDiff, line string) {
	match := hunkPattern.FindStringSubmatch(line)
	if match == nil {
		return
	}
	count := func(text string) int {
		if text == "" {
			return 1
		}
		n, _ := strconv.Atoi(text)
		return n
	}
	p.left, _ = strconv.Atoi(match[1])
	p.right, _ = strconv.Atoi(match[3])
	p.leftRest, p.rightRest = count(match[2]), count(match[4])
	file.hunks = append(file.hunks, Hunk{Path: file.path, Header: line})
}

func (p *diffParser) body(text string) {
	if strings.HasPrefix(text, `\`) { // "\ No newline at end of file"
		return
	}
	file := p.current()
	hunk := &file.hunks[len(file.hunks)-1]
	kind := byte(' ')
	if text != "" {
		kind, text = text[0], text[1:]
	}
	line := Line{Kind: kind, Text: text}
	switch kind {
	case '+':
		line.Right = p.right
		p.right, p.rightRest = p.right+1, p.rightRest-1
	case '-':
		line.Left = p.left
		p.left, p.leftRest = p.left+1, p.leftRest-1
	default:
		line.Kind, line.Right = ' ', p.right
		p.left, p.leftRest = p.left+1, p.leftRest-1
		p.right, p.rightRest = p.right+1, p.rightRest-1
	}
	hunk.Lines = append(hunk.Lines, line)
}

// gitHeaderPath reads the new path of "a/x b/y"; later headers override it.
func gitHeaderPath(rest string) string {
	if at := strings.LastIndex(rest, " b/"); at >= 0 {
		return rest[at+3:]
	}
	if at := strings.LastIndex(rest, ` "b/`); at >= 0 {
		return strings.TrimPrefix(unquote(rest[at+1:]), "b/")
	}
	return rest
}

// diffPath returns "" for /dev/null, so a deletion keeps its old path.
func diffPath(name, prefix string) string {
	name = unquote(strings.TrimSuffix(name, "\t"))
	if name == "/dev/null" {
		return ""
	}
	return strings.TrimPrefix(name, prefix)
}

func unquote(name string) string {
	if out, err := strconv.Unquote(name); err == nil {
		return out
	}
	return name
}
