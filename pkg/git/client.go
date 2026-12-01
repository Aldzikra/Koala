package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

var whitelistedSubcommands = map[string]bool{
	"status":   true,
	"diff":     true,
	"log":      true,
	"add":      true,
	"commit":   true,
	"branch":   true,
	"switch":   true,
	"checkout": true,
	"stash":    true,
	"fetch":    true,
	"pull":     true,
	"push":     true,
}

// Client wraps git operations in a repository sandbox.
type Client struct {
	repoRoot string
}

// New creates a new git client for the given repository root.
func New(repoRoot string) *Client {
	return &Client{repoRoot: repoRoot}
}

func (c *Client) run(ctx context.Context, args ...string) (string, string, error) {
	if len(args) == 0 {
		return "", "", fmt.Errorf("%w: empty subcommand", ErrInvalidSubcommand)
	}
	subcmd := args[0]
	if !whitelistedSubcommands[subcmd] {
		return "", "", fmt.Errorf("%w: %s", ErrInvalidSubcommand, subcmd)
	}

	// Reject force flags
	for _, arg := range args {
		if arg == "--force" || arg == "-f" || strings.HasPrefix(arg, "--force=") || strings.HasPrefix(arg, "--force-with-lease") {
			return "", "", fmt.Errorf("%w: force flag not allowed", ErrForbidden)
		}
	}

	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // git subcommand execution with whitelisted subcommands and args slice
	cmd.Dir = c.repoRoot
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "LC_ALL=C")

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	outStr := stdout.String()
	errStr := stderr.String()

	if err != nil {
		return outStr, errStr, classifyError(err, outStr+errStr)
	}
	return outStr, errStr, nil
}

func classifyError(err error, stderr string) error {
	lower := strings.ToLower(stderr + " " + err.Error())
	if strings.Contains(lower, "authentication failed") ||
		strings.Contains(lower, "permission denied") ||
		strings.Contains(lower, "could not read from remote repository") {
		return fmt.Errorf("%w: %s", ErrAuthFailed, strings.TrimSpace(stderr))
	}
	if strings.Contains(lower, "non-fast-forward") ||
		strings.Contains(lower, "fetch first") ||
		strings.Contains(lower, "updates were rejected because") {
		return fmt.Errorf("%w: %s", ErrNonFastForward, strings.TrimSpace(stderr))
	}
	if strings.Contains(lower, "conflict") ||
		strings.Contains(lower, "automatic merge failed") {
		return fmt.Errorf("%w: %s", ErrConflict, strings.TrimSpace(stderr))
	}
	if strings.Contains(lower, "nothing to commit") {
		return ErrNothingToCommit
	}
	if detail := strings.TrimSpace(stderr); detail != "" {
		return fmt.Errorf("git: %s", detail)
	}
	return err
}

// Status returns the git status.
func (c *Client) Status(ctx context.Context) (string, error) {
	out, _, err := c.run(ctx, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	return out, nil
}

// Diff returns git diff.
func (c *Client) Diff(ctx context.Context, staged bool) (string, error) {
	args := []string{"diff"}
	if staged {
		args = append(args, "--staged")
	}
	out, _, err := c.run(ctx, args...)
	if err != nil {
		return "", err
	}
	return out, nil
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
	var entries []LogEntry
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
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
	return entries, nil
}

// Add stages paths.
func (c *Client) Add(ctx context.Context, paths []string) error {
	if len(paths) == 0 {
		paths = []string{"."}
	}
	args := append([]string{"add", "--"}, paths...)
	_, _, err := c.run(ctx, args...)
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

// Branches returns repository branches.
func (c *Client) Branches(ctx context.Context) ([]BranchInfo, error) {
	out, _, err := c.run(ctx, "branch", "-vv")
	if err != nil {
		return nil, err
	}
	var branches []BranchInfo
	lines := strings.Split(out, "\n")
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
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
		// Parse [origin/main: ahead 1] or similar if present
		for _, f := range fields {
			if strings.HasPrefix(f, "[") && strings.HasSuffix(f, "]") {
				upstream = strings.Trim(f, "[]")
				if idx := strings.Index(upstream, ":"); idx >= 0 {
					upstream = upstream[:idx]
				}
				break
			}
		}
		branches = append(branches, BranchInfo{
			Name:     name,
			Current:  current,
			Upstream: upstream,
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

// Stash runs git stash push or pop.
func (c *Client) Stash(ctx context.Context, opts StashOptions) error {
	action := opts.Action
	if action == "" {
		action = "push"
	}
	if action != "push" && action != "pop" {
		return fmt.Errorf("%w: stash %s", ErrForbidden, action)
	}
	args := []string{"stash", action}
	if action == "push" && opts.Message != "" {
		args = append(args, "-m", opts.Message)
	}
	_, _, err := c.run(ctx, args...)
	return err
}

// Fetch fetches from remote.
func (c *Client) Fetch(ctx context.Context, remote string) error {
	if remote == "" {
		remote = "origin"
	}
	if err := checkRef(remote); err != nil {
		return err
	}
	_, _, err := c.run(ctx, "fetch", remote)
	return err
}

// Pull pulls from remote. An empty branch means the current branch.
func (c *Client) Pull(ctx context.Context, opts PullOptions) error {
	remote, branch, hasUpstream, err := c.target(ctx, opts.Remote, opts.Branch)
	if err != nil {
		return err
	}
	// Rebase is out of scope for v1, so divergence is always merged.
	args := []string{"pull", "--no-rebase", "--no-edit"}
	// With nothing specified, follow the configured upstream.
	if opts.Remote != "" || opts.Branch != "" || !hasUpstream {
		args = append(args, remote, branch)
	}
	_, _, err = c.run(ctx, args...)
	return err
}

// Push pushes to remote. An empty branch means the current branch, whose
// upstream is set on the first push.
func (c *Client) Push(ctx context.Context, opts PushOptions) error {
	remote, branch, hasUpstream, err := c.target(ctx, opts.Remote, opts.Branch)
	if err != nil {
		return err
	}
	args := []string{"push"}
	if opts.SetUpstream || (opts.Branch == "" && !hasUpstream) {
		args = append(args, "-u")
	}
	_, _, err = c.run(ctx, append(args, remote, branch)...)
	return err
}

// CurrentBranch returns the checked-out branch, or "" on a detached HEAD.
func (c *Client) CurrentBranch(ctx context.Context) (string, error) {
	out, _, err := c.run(ctx, "branch", "--show-current")
	return strings.TrimSpace(out), err
}

func (c *Client) target(ctx context.Context, remote, branch string) (string, string, bool, error) {
	if remote == "" {
		remote = "origin"
	}
	if branch == "" {
		current, err := c.CurrentBranch(ctx)
		if err != nil {
			return "", "", false, err
		}
		if current == "" {
			return "", "", false, fmt.Errorf("git: not on a branch; specify one explicitly")
		}
		branch = current
	}
	for _, ref := range []string{remote, branch} {
		if err := checkRef(ref); err != nil {
			return "", "", false, err
		}
	}
	out, _, err := c.run(ctx, "status", "--porcelain", "--branch", "--untracked-files=no")
	if err != nil {
		return "", "", false, err
	}
	header, _, _ := strings.Cut(out, "\n")
	return remote, branch, strings.Contains(header, "..."), nil
}

var refPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./#@+-]*$`)

// checkRef guards model-supplied names: a leading "-" would be parsed as an
// option (--upload-pack runs commands), "+ref" force-pushes, ":ref" deletes,
// and "ext::" runs commands.
func checkRef(name string) error {
	if !refPattern.MatchString(name) {
		return fmt.Errorf("%w: invalid remote or branch name %q", ErrForbidden, name)
	}
	return nil
}
