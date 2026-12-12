// Package gh wraps the GitHub CLI so Koala never stores GitHub credentials.
// Every call runs the user's own gh binary in the repository root with a small
// allowlist of subcommands and flags.
package gh

import "time"

const defaultTimeout = 30 * time.Second

// Client runs gh inside one repository.
type Client struct {
	repoRoot string
	timeout  time.Duration
}

// New creates a client rooted at repoRoot.
func New(repoRoot string) *Client {
	return &Client{repoRoot: repoRoot, timeout: defaultTimeout}
}

// WithTimeout returns a copy that gives each call a different timeout. Zero
// keeps the default.
func (c *Client) WithTimeout(timeout time.Duration) *Client {
	clone := *c
	if timeout > 0 {
		clone.timeout = timeout
	}
	return &clone
}

// Timeout is the effective timeout applied to one gh call.
func (c *Client) Timeout() time.Duration {
	if c.timeout > 0 {
		return c.timeout
	}
	return defaultTimeout
}
