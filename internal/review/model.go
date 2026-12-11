// Package review turns a pull request into what a model needs to review it and
// checks the model's draft against the diff. It does no IO.
package review

import (
	"github.com/aldzikra/koala/internal/codeinspect"
	"github.com/aldzikra/koala/pkg/gh"
	"github.com/aldzikra/koala/pkg/gitsec"
)

// Input is everything known about the pull request.
type Input struct {
	Meta  gh.PRMeta
	Files []gh.PRFile
	Diff  string
	// Contents holds changed files as they are at the head, for generated
	// file headers. It may be incomplete.
	Contents map[string]string
	Findings []codeinspect.Finding
	Secrets  []gitsec.Finding
	Checks   []gh.Check
}

// Options bounds one batch and picks which one to show.
type Options struct {
	MaxLines int
	MaxBytes int
	Batch    int
}

// Line is one diff line. Left is set for removed lines, Right otherwise.
type Line struct {
	Kind        byte // '+', '-', or ' '
	Left, Right int
	Text        string
}

// Hunk is one @@ block of a file.
type Hunk struct {
	Path   string
	Header string
	Lines  []Line
}

// Hotspot is a place worth a closer look. Path is empty for the whole PR.
type Hotspot struct {
	Path   string
	Line   int
	Reason string
}

// Skipped is a file left out of the detailed review.
type Skipped struct {
	Path   string
	Reason string
}

// Context is the prepared review of one batch.
type Context struct {
	Meta           gh.PRMeta
	Summary        string
	Risk           string
	Hunks          []Hunk
	Hotspots       []Hotspot
	Skipped        []Skipped
	Unreviewed     []string
	Batch, Batches int
	// Anchors are the lines of every changed file that may take a comment,
	// including files outside this batch.
	Anchors Anchors
	// All holds the masked hunks of every file, for the approval card.
	All []Hunk
}

// Anchors maps a path to its commentable lines on each side.
type Anchors map[string]map[string]map[int]int

// Side names used by GitHub.
const (
	SideRight = "RIGHT"
	SideLeft  = "LEFT"
)

// add records a line and the hunk it belongs to.
func (a Anchors) add(path, side string, line, hunk int) {
	if a[path] == nil {
		a[path] = map[string]map[int]int{SideRight: {}, SideLeft: {}}
	}
	a[path][side][line] = hunk
}

// Hunk returns the hunk holding a line, and whether the line is in the diff.
func (a Anchors) Hunk(path, side string, line int) (int, bool) {
	hunk, ok := a[path][side][line]
	return hunk, ok
}
