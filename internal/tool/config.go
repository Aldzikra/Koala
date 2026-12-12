// config.go holds the registry configuration shared by the built-in tools.
package tool

import (
	"time"

	"github.com/aldzikra/koala/internal/codeinspect"
	"github.com/aldzikra/koala/internal/journal"
	"github.com/aldzikra/koala/pkg/gh"
)

// Config configures the built-in tool registry.
type Config struct {
	GitOps   GitOpsPolicy
	GitHub   GitHubConfig
	Refactor RefactorConfig
	Checks   ChecksConfig
	Security SecurityConfig
	// ReviewSignature adds a footer to submitted review comments.
	ReviewSignature bool
	// Journal records state changes and enables the undo tool; nil disables both.
	Journal *journal.Service
}

// RefactorConfig carries the inspection thresholds.
type RefactorConfig struct {
	Limits codeinspect.Limits
}

// ChecksConfig names the only commands run_checks may execute.
type ChecksConfig struct {
	Test    string
	Lint    string
	Build   string
	Timeout time.Duration
}

// GitHubConfig configures the github_ops tool. A nil Client leaves the tool
// unregistered, so github.enabled=false needs no extra flag inside the tool.
type GitHubConfig struct {
	Client              *gh.Client
	DefaultMerge        string
	RequireConfirmMerge bool
	ProtectedBranches   []string
	Timeout             time.Duration
}

// DefaultGitHubConfig registers github_ops against the user's gh CLI.
func DefaultGitHubConfig(repoRoot string) GitHubConfig {
	return GitHubConfig{
		Client:              gh.New(repoRoot),
		DefaultMerge:        "squash",
		RequireConfirmMerge: true,
		ProtectedBranches:   []string{"main", "master"},
		Timeout:             30 * time.Second,
	}
}
