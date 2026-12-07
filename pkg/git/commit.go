// commit.go stages changes and reads commit history, ranges, and merge bases.
package git

import (
	"context"
	"fmt"
	"strings"
)

// Add stages paths.
func (c *Client) Add(ctx context.Context, paths []string) error {
	if len(paths) == 0 {
		paths = []string{"."}
	}
	clean, err := checkPaths(paths)
	if err != nil {
		return err
	}
	args := append([]string{"add", "--"}, clean...)
	_, _, err = c.run(ctx, args...)
	return err
}

// Commit commits staged changes.
func (c *Client) Commit(ctx context.Context, opts CommitOptions) error {
	args := []string{"commit", "-m", opts.Message}
	if opts.All {
		args = append(args, "-a")
	}
	_, _, err := c.run(ctx, args...)
	return err
}

// Log returns recent commit log entries.
func (c *Client) Log(ctx context.Context, limit int) ([]LogEntry, error) {
	if limit <= 0 {
		limit = 10
	}
	format := "--pretty=format:%H%x1f%an%x1f%ad%x1f%s"
	out, _, err := c.run(ctx, "log", fmt.Sprintf("-n%d", limit), format)
	if err != nil {
		return nil, err
	}
	return parseLog(out), nil
}

// LogRange returns commits in a range such as main..HEAD.
func (c *Client) LogRange(ctx context.Context, rangeSpec string, limit int) ([]LogEntry, error) {
	if err := checkRange(rangeSpec); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 10
	}
	out, _, err := c.run(ctx, "log", fmt.Sprintf("-n%d", limit),
		"--pretty=format:%H%x1f%an%x1f%ad%x1f%s", rangeSpec, "--")
	if err != nil {
		return nil, fmt.Errorf("log %s: %w", rangeSpec, err)
	}
	return parseLog(out), nil
}

// MergeBase returns the merge base of two refs.
func (c *Client) MergeBase(ctx context.Context, a, b string) (string, error) {
	if err := checkRef(a); err != nil {
		return "", err
	}
	if err := checkRef(b); err != nil {
		return "", err
	}
	out, _, err := c.run(ctx, "merge-base", a, b)
	if err != nil {
		return "", fmt.Errorf("merge-base %s %s: %w", a, b, err)
	}
	return strings.TrimSpace(out), nil
}

func parseLog(out string) []LogEntry {
	var entries []LogEntry
	for _, line := range nonEmptyLines(strings.TrimSpace(out)) {
		parts := strings.Split(line, "\x1f")
		if len(parts) >= 4 {
			entries = append(entries, LogEntry{
				Hash:    parts[0],
				Author:  parts[1],
				Date:    parts[2],
				Message: parts[3],
			})
		}
	}
	return entries
}
