// Package prompt loads and renders Koala's system prompt templates.
package prompt

// Data is the input for the system prompt template.
type Data struct {
	RepoName string
	RepoRoot string
	Date     string
	Tree     string
	Files    []File
}

// File is one file included as conversation context.
type File struct {
	Path      string
	Content   string
	Truncated bool
}
