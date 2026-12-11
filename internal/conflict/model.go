// Package conflict parses conflict markers, resolves the blocks that are
// certainly safe, and applies resolutions. It does no IO.
package conflict

// Kinds of conflicted file.
const (
	KindContent      = "content"
	KindAddAdd       = "add/add"
	KindDeleteModify = "delete/modify"
	KindRename       = "rename"
	KindBinary       = "binary"
)

// Strategies of a resolution.
const (
	Ours           = "ours"
	Theirs         = "theirs"
	BothOursFirst  = "both_ours_first"
	BothTheirFirst = "both_theirs_first"
	Custom         = "custom"
)

// Stages are the index versions of a conflicted file.
type Stages struct {
	Base, Ours, Theirs          string
	HasBase, HasOurs, HasTheirs bool
}

// Block is one conflict. Lines have no line ending. HasBase is set by diff3
// markers or when the base could be recovered from the index.
type Block struct {
	Index              int
	StartLine, EndLine int
	Ours, Base, Theirs []string
	HasBase            bool
	Context            [2][]string
}

// FileConflict is one conflicted file. Only content and add/add conflicts have
// blocks.
type FileConflict struct {
	Path     string
	Kind     string
	Blocks   []Block
	Language string
}

// Mergeable reports whether the file is resolved block by block.
func (f FileConflict) Mergeable() bool { return f.Kind == KindContent || f.Kind == KindAddAdd }

// Resolution answers one block.
type Resolution struct {
	BlockIndex int      `json:"block"`
	Strategy   string   `json:"strategy"`
	Lines      []string `json:"lines,omitempty"`
	Rationale  string   `json:"rationale"`
}
