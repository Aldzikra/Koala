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
)

// Options configures context limits.
type Options struct {
	Depth        int
	MaxEntries   int
	MaxFileBytes int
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
