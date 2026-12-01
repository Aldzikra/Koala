// Package repository builds read-only repository context for the assistant:
// a gitignore-aware file tree and sandboxed file reads.
package repository

import "strings"

const (
	// DefaultDepth is the directory depth included in the tree.
	DefaultDepth = 3
	// DefaultMaxEntries caps the number of tree entries.
	DefaultMaxEntries = 2000
	// DefaultMaxFileBytes caps how much of a file is included as context.
	DefaultMaxFileBytes = 128 << 10
	// DefaultMaxWriteBytes caps the size of a sandboxed write.
	DefaultMaxWriteBytes = 1 << 20
	// DefaultMaxMatches caps the number of grep results.
	DefaultMaxMatches = 200
)

// Options configures context limits.
type Options struct {
	Depth         int
	MaxEntries    int
	MaxFileBytes  int
	MaxWriteBytes int
	MaxMatches    int
}

func (o Options) withDefaults() Options {
	if o.Depth <= 0 {
		o.Depth = DefaultDepth
	}
	if o.MaxEntries <= 0 {
		o.MaxEntries = DefaultMaxEntries
	}
	if o.MaxFileBytes <= 0 {
		o.MaxFileBytes = DefaultMaxFileBytes
	}
	if o.MaxWriteBytes <= 0 {
		o.MaxWriteBytes = DefaultMaxWriteBytes
	}
	if o.MaxMatches <= 0 {
		o.MaxMatches = DefaultMaxMatches
	}
	return o
}

// TreeEntry is one file or directory in the repository tree.
type TreeEntry struct {
	Path  string
	IsDir bool
	Size  int64
}

// Tree is a bounded snapshot of the repository layout.
type Tree struct {
	Entries   []TreeEntry
	Truncated bool
}

// String renders the tree one entry per line, directories with a trailing
// slash.
func (t Tree) String() string {
	var b strings.Builder
	for _, entry := range t.Entries {
		b.WriteString(entry.Path)
		if entry.IsDir {
			b.WriteByte('/')
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// FileContent is the text of one file included as context.
type FileContent struct {
	Path      string
	Content   string
	Truncated bool
}

// DirEntry is one entry returned by ListDir.
type DirEntry struct {
	Name  string
	IsDir bool
	Size  int64
}

// WriteResult reports a sandboxed file write.
type WriteResult struct {
	Path    string
	Bytes   int
	Created bool
}

// GrepOptions bounds a repository search.
type GrepOptions struct {
	Pattern         string
	CaseInsensitive bool
	MaxMatches      int
	MaxFileBytes    int
}

// Match is one grep hit.
type Match struct {
	Path string
	Line int
	Text string
}

// GrepResult is a bounded set of grep hits.
type GrepResult struct {
	Matches   []Match
	Truncated bool
}
