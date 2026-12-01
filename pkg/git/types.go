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
}

// StashOptions configures git stash actions.
type StashOptions struct {
	Action  string // "push" or "pop"
	Message string
}
