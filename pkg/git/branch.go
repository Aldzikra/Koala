// branch.go lists, creates, renames, deletes, and switches branches, including
// their ahead/behind tracking state.
package git

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// BranchRename renames a local branch.
func (c *Client) BranchRename(ctx context.Context, from, to string) error {
	if err := checkRef(from); err != nil {
		return err
	}
	if err := checkRef(to); err != nil {
		return err
	}
	_, _, err := c.run(ctx, "branch", "-m", from, to)
	if err != nil {
		return fmt.Errorf("rename branch %s to %s: %w", from, to, err)
	}
	return nil
}

// BranchDeleteMerged deletes a branch only when git considers it merged.
func (c *Client) BranchDeleteMerged(ctx context.Context, name string) error {
	return c.BranchDelete(ctx, name, false)
}

// BranchDelete deletes a branch. force uses -D and therefore discards commits
// that are not merged; callers must gate it behind an explicit policy.
func (c *Client) BranchDelete(ctx context.Context, name string, force bool) error {
	if err := checkRef(name); err != nil {
		return err
	}
	flag := "-d"
	if force {
		flag = "-D"
	}
	_, _, err := c.run(ctx, "branch", flag, name)
	if err != nil {
		return fmt.Errorf("delete branch %s: %w", name, err)
	}
	return nil
}

// Branches returns repository branches.
func (c *Client) Branches(ctx context.Context) ([]BranchInfo, error) {
	out, _, err := c.run(ctx, "branch", "-vv")
	if err != nil {
		return nil, err
	}
	var branches []BranchInfo
	for _, line := range nonEmptyLines(out) {
		current := false
		if strings.HasPrefix(line, "*") {
			current = true
			line = line[1:]
		}
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) == 0 {
			continue
		}
		name := fields[0]
		upstream := ""
		ahead, behind := 0, 0
		// Parse [origin/main: ahead 1, behind 2] or [gone].
		for i, f := range fields {
			if !strings.HasPrefix(f, "[") {
				continue
			}
			info := strings.Join(fields[i:], " ")
			if end := strings.Index(info, "]"); end >= 0 {
				info = info[:end]
			}
			info = strings.Trim(info, "[]")
			if idx := strings.Index(info, ":"); idx >= 0 {
				upstream = info[:idx]
				tail := info[idx+1:]
				ahead = metricValue(tail, "ahead")
				behind = metricValue(tail, "behind")
			} else {
				upstream = info
			}
			break
		}
		branches = append(branches, BranchInfo{
			Name:     name,
			Current:  current,
			Upstream: upstream,
			Ahead:    ahead,
			Behind:   behind,
		})
	}
	return branches, nil
}

// BranchCreate creates a new branch and optionally switches to it.
func (c *Client) BranchCreate(ctx context.Context, opts BranchOptions) error {
	if err := checkRef(opts.Name); err != nil {
		return err
	}
	args := []string{"branch", opts.Name}
	_, _, err := c.run(ctx, args...)
	if err != nil {
		return err
	}
	if opts.Switch {
		return c.Switch(ctx, opts.Name)
	}
	return nil
}

// Switch switches branch.
func (c *Client) Switch(ctx context.Context, branch string) error {
	if err := checkRef(branch); err != nil {
		return err
	}
	_, _, err := c.run(ctx, "switch", branch)
	return err
}

func metricValue(text, name string) int {
	idx := strings.Index(text, name+" ")
	if idx < 0 {
		return 0
	}
	value := text[idx+len(name)+1:]
	end := strings.IndexAny(value, ",]")
	if end >= 0 {
		value = value[:end]
	}
	n, _ := strconv.Atoi(strings.TrimSpace(value))
	return n
}

// LocalBranches lists local branch names.
func (c *Client) LocalBranches(ctx context.Context) ([]string, error) {
	out, _, err := c.run(ctx, "for-each-ref", "refs/heads", "--format=%(refname:lstrip=2)")
	if err != nil {
		return nil, fmt.Errorf("list local branches: %w", err)
	}
	return nonEmptyLines(strings.TrimSpace(out)), nil
}
