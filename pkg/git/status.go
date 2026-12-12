// status.go reads repository status, branch tracking state, and porcelain
// snapshots.
package git

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// Status returns the git status.
func (c *Client) Status(ctx context.Context) (string, error) {
	out, _, err := c.run(ctx, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	return out, nil
}

// StatusPorcelainZ returns the raw NUL-separated porcelain v2 status. It is
// used for cheap change fingerprints by the repository watcher.
func (c *Client) StatusPorcelainZ(ctx context.Context) (string, error) {
	out, _, err := c.run(ctx, "status", "--porcelain=v2", "-z")
	if err != nil {
		return "", err
	}
	return out, nil
}

// StatusSnapshot returns the current branch, tracking information, and file
// states from `git status --porcelain=v2 --branch`. It never mutates the
// repository.
func (c *Client) StatusSnapshot(ctx context.Context) (StatusSnapshot, error) {
	out, _, err := c.run(ctx, "status", "--porcelain=v2", "--branch")
	if err != nil {
		return StatusSnapshot{}, err
	}
	snap := ParseStatusSnapshot(out)
	if snap.Branch != "" && snap.Branch != "(detached)" && !snap.NoCommits {
		// The branch's upstream is not the pull request base: a feature
		// branch may track a different remote branch. Prefer the repository
		// default and keep the upstream only when no default is known.
		if base := c.defaultBase(ctx); base != "" {
			snap.Base = base
		} else if snap.Base == snap.Branch {
			snap.Base = ""
		}
	}
	return snap, nil
}

// defaultBase names the branch a new change would most likely target. It is
// best-effort: a repository without main or master simply has no base.
func (c *Client) defaultBase(ctx context.Context) string {
	// origin/HEAD is the remote's default branch and is more accurate than
	// guessing main or master.
	if out, _, err := c.run(ctx, "rev-parse", "--abbrev-ref", "origin/HEAD"); err == nil {
		if name := strings.TrimPrefix(strings.TrimSpace(out), "origin/"); name != "" && name != "HEAD" {
			return name
		}
	}
	for _, name := range []string{"main", "master"} {
		if _, _, err := c.run(ctx, "rev-parse", "--verify", "--quiet", "refs/heads/"+name); err == nil {
			return name
		}
	}
	return ""
}

// ParseStatusSnapshot parses `git status --porcelain=v2 --branch` output.
func ParseStatusSnapshot(out string) StatusSnapshot {
	var snap StatusSnapshot
	for _, raw := range nonEmptyLines(out) {
		if strings.HasPrefix(raw, "# ") {
			parseStatusHeader(&snap, strings.TrimPrefix(raw, "# "))
			continue
		}
		switch raw[0] {
		case '1':
			fields := strings.SplitN(raw, " ", 9)
			if len(fields) < 9 || len(fields[1]) < 2 {
				continue
			}
			snap.addFile(fields[8], fields[1][0], fields[1][1])
		case '2':
			fields := strings.SplitN(raw, " ", 10)
			if len(fields) < 10 || len(fields[1]) < 2 {
				continue
			}
			path := fields[9]
			if tab := strings.LastIndexByte(path, '\t'); tab >= 0 {
				path = path[:tab]
			}
			snap.addFile(path, fields[1][0], fields[1][1])
		case 'u':
			fields := strings.SplitN(raw, " ", 11)
			if len(fields) < 11 || len(fields[1]) < 2 {
				continue
			}
			snap.addFile(fields[10], fields[1][0], fields[1][1])
		case '?':
			path := strings.TrimPrefix(raw[1:], " ")
			snap.Files = append(snap.Files, FileState{Path: path, Index: "?", Work: "?"})
			snap.Modified++
		}
	}
	return snap
}

func parseStatusHeader(snap *StatusSnapshot, header string) {
	switch {
	case strings.HasPrefix(header, "branch.oid "):
		if strings.TrimSpace(strings.TrimPrefix(header, "branch.oid ")) == "(initial)" {
			snap.NoCommits = true
		}
	case strings.HasPrefix(header, "branch.head "):
		head := strings.TrimSpace(strings.TrimPrefix(header, "branch.head "))
		if head == "(detached)" {
			snap.Branch = "(detached)"
		} else if head != "" {
			snap.Branch = head
		}
	case strings.HasPrefix(header, "branch.upstream "):
		snap.Upstream = strings.TrimSpace(strings.TrimPrefix(header, "branch.upstream "))
		if idx := strings.IndexByte(snap.Upstream, '/'); idx >= 0 {
			// A branch pushed with -u tracks itself; that is not a base.
			if base := snap.Upstream[idx+1:]; base != snap.Branch {
				snap.Base = base
			}
		}
	case strings.HasPrefix(header, "branch.ab "):
		fields := strings.Fields(strings.TrimPrefix(header, "branch.ab "))
		for _, field := range fields {
			value, err := strconv.Atoi(strings.TrimSpace(field[1:]))
			if err != nil || field == "" {
				continue
			}
			switch field[0] {
			case '+':
				snap.Ahead = value
			case '-':
				snap.Behind = value
			}
		}
	}
}

func (s *StatusSnapshot) addFile(path string, index, work byte) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	state := FileState{Path: path, Index: string(index), Work: string(work)}
	s.Files = append(s.Files, state)
	if index != '.' && index != '?' {
		s.Staged++
	}
	if work != '.' && work != '?' {
		s.Modified++
	}
	if index == 'D' || work == 'D' {
		s.Deleted++
	}
}

// CurrentBranch returns the checked-out branch, or "" on a detached HEAD.
func (c *Client) CurrentBranch(ctx context.Context) (string, error) {
	out, _, err := c.run(ctx, "branch", "--show-current")
	return strings.TrimSpace(out), err
}

// Upstream returns the configured upstream of the current branch.
func (c *Client) Upstream(ctx context.Context) (string, error) {
	out, _, err := c.run(ctx, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	if err != nil {
		return "", fmt.Errorf("resolve upstream: %w", err)
	}
	return strings.TrimSpace(out), nil
}
