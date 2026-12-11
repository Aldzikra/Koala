// Package gitsec audits a repository for secrets that are committed, about to
// be committed, or one "git add ." away from it. It never returns a secret:
// every detail is redacted.
package gitsec

// Severity ranks a finding.
type Severity int

// Severities, from a note to something that blocks a commit.
const (
	Info Severity = iota
	Warning
	Critical
)

// String returns the lower-case name.
func (s Severity) String() string {
	switch s {
	case Critical:
		return "critical"
	case Warning:
		return "warning"
	default:
		return "info"
	}
}

// MarshalText renders the severity by name in JSON.
func (s Severity) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// Finding kinds.
const (
	TrackedSecretFile   = "tracked_secret_file"
	UnignoredSecretFile = "unignored_secret_file"
	SecretInStaged      = "secret_in_staged"
	SecretInDiff        = "secret_in_diff"
	SecretInHistory     = "secret_in_history"
	GitignoreMissing    = "gitignore_missing"
	RemoteURLAuth       = "credential_in_remote"
	ConfigAuth          = "credential_in_config"
)

// Finding is one problem. Detail is redacted and never holds the secret.
type Finding struct {
	Kind     string   `json:"kind"`
	Severity Severity `json:"severity"`
	Path     string   `json:"path,omitempty"`
	Line     int      `json:"line,omitempty"`
	Detail   string   `json:"detail"`
	Fix      string   `json:"fix"`
}

// Scope selects which checks run.
type Scope int

const (
	// ScopeFull runs every check.
	ScopeFull Scope = iota
	// ScopeGuard checks what the next add or commit could leak.
	ScopeGuard
	// ScopeStaged checks only the index, for a pre-commit hook.
	ScopeStaged
)

// Options configures an audit.
type Options struct {
	Scope Scope
	// Stacks are language names (go, node, python, rust) that decide which
	// .gitignore entries are expected.
	Stacks       []string
	History      bool
	HistoryLimit int
	// AllowPaths are files tracked on purpose, such as test fixtures. An entry
	// is an exact path, a directory ending in "/", or a path.Match pattern.
	// Their findings are downgraded to Info.
	AllowPaths []string
	// Worktree also scans unstaged changes, for "git commit -a".
	Worktree bool
}

// DefaultHistoryLimit bounds the history scan.
const DefaultHistoryLimit = 500
