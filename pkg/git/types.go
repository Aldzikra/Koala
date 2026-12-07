package git

// CommitOptions configures a git commit.
type CommitOptions struct {
	Message string
	All     bool
}

// BranchOptions configures branch creation or switching.
type BranchOptions struct {
	Name   string
	Switch bool
}

// PushOptions configures git push.
type PushOptions struct {
	Remote      string
	Branch      string
	SetUpstream bool
}

// PullOptions configures git pull.
type PullOptions struct {
	Remote string
	Branch string
}

// LogEntry represents a single commit in git log.
type LogEntry struct {
	Hash    string
	Author  string
	Date    string
	Message string
}

// BranchInfo represents a git branch.
type BranchInfo struct {
	Name     string
	Current  bool
	Upstream string
	Ahead    int
	Behind   int
}

// FileState is one path in the working tree as reported by
// `git status --porcelain=v2`. Index and Work are single status letters such
// as M, A, D, R, or ? (untracked); a dot means unchanged.
type FileState struct {
	Path  string
	Index string
	Work  string
}

// StatusSnapshot is a compact, display-ready repository status.
type StatusSnapshot struct {
	Branch    string
	Upstream  string
	Base      string
	Ahead     int
	Behind    int
	Staged    int
	Modified  int
	Deleted   int
	NoCommits bool
	Files     []FileState
}

// StashOptions configures git stash actions.
type StashOptions struct {
	Action  string // "push" or "pop"
	Message string
}

// FileStat is one entry from a diff summary. Status is the first letter of the
// git name-status code: A, M, D or R. Renames carry the previous path in
// OldPath.
type FileStat struct {
	Path    string
	OldPath string
	Status  string
	Added   int
	Deleted int
	Binary  bool
}

// Hunk is one unified-diff hunk together with the file header needed by
// git apply.
type Hunk struct {
	Index  int
	Header string
	Patch  string
}

// StashEntry is one entry from git stash list.
type StashEntry struct {
	Ref     string
	Message string
}

// BlameLine is one annotated line from git blame.
type BlameLine struct {
	Commit  string
	Author  string
	Date    string
	Line    int
	Text    string
	Summary string
}

// Backup is a ref under refs/koala/backup.
type Backup struct {
	Ref  string
	Hash string
	Date string
}
