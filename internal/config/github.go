package config

import (
	"fmt"
	"strings"
	"time"
)

const defaultGitHubPoll = 60 * time.Second

// GitHubConfig controls the GitHub CLI integration. Koala never stores a
// GitHub token; gh owns authentication.
type GitHubConfig struct {
	// Enabled registers the github_ops tool and starts PR polling.
	Enabled bool `mapstructure:"enabled" json:"enabled"`
	// PollChecks is how often the sidebar refreshes running checks.
	PollChecks time.Duration `mapstructure:"poll_checks" json:"poll_checks"`
	// DefaultMerge is the merge method used when a request omits one.
	DefaultMerge string `mapstructure:"default_merge" json:"default_merge"`
	// RequireConfirmMerge keeps merge, rerun, and comment behind an explicit
	// confirmation even in "allow all" mode.
	RequireConfirmMerge bool `mapstructure:"require_confirm_merge" json:"require_confirm_merge"`
}

func normalizeGitHub(c *Config) {
	c.GitHub.DefaultMerge = strings.ToLower(strings.TrimSpace(c.GitHub.DefaultMerge))
	if c.GitHub.DefaultMerge == "" {
		c.GitHub.DefaultMerge = "squash"
	}
	if c.GitHub.PollChecks <= 0 {
		c.GitHub.PollChecks = defaultGitHubPoll
	}
}

func (c *Config) validateGitHub() error {
	switch c.GitHub.DefaultMerge {
	case "", "squash", "merge", "rebase":
		return nil
	default:
		return fmt.Errorf("github.default_merge %q must be one of squash, merge, rebase", c.GitHub.DefaultMerge)
	}
}
