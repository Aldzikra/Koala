// remote.go fetches, pulls, pushes, resolves refs, and reports remote URLs
// with credentials stripped.
package git

import (
	"context"
	"fmt"
	"strings"
)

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

// FetchPrune fetches and drops tracking refs whose remote branch is gone.
func (c *Client) FetchPrune(ctx context.Context, remote string) error {
	if err := checkRef(remote); err != nil {
		return err
	}
	_, _, err := c.run(ctx, "fetch", "--prune", remote)
	return err
}

// PullFFOnly fast-forwards the current branch, never creating a merge.
func (c *Client) PullFFOnly(ctx context.Context, remote, branch string) error {
	for _, ref := range []string{remote, branch} {
		if err := checkRef(ref); err != nil {
			return err
		}
	}
	_, _, err := c.run(ctx, "pull", "--ff-only", remote, branch)
	return err
}

// DeleteRemoteBranch deletes branch on remote. It is the only path that may
// pass --delete to git push; callers must have verified that it is merged.
func (c *Client) DeleteRemoteBranch(ctx context.Context, remote, branch string) error {
	for _, ref := range []string{remote, branch} {
		if err := checkRef(ref); err != nil {
			return err
		}
	}
	// refs/heads/ keeps a tag of the same name out of reach.
	if _, _, err := c.execGit(ctx, "", "push", remote, "--delete", "refs/heads/"+branch); err != nil {
		return fmt.Errorf("delete %s/%s: %w", remote, branch, err)
	}
	return nil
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

// RemoteURL returns the URL of origin with credentials removed.
func (c *Client) RemoteURL(ctx context.Context) (string, error) {
	out, _, err := c.run(ctx, "remote", "get-url", "origin")
	if err != nil {
		return "", fmt.Errorf("remote url: %w", err)
	}
	return stripCredentials(strings.TrimSpace(out)), nil
}

// ResolveRef expands a ref such as stash@{0} to a commit hash.
func (c *Client) ResolveRef(ctx context.Context, ref string) (string, error) {
	if err := checkRef(ref); err != nil {
		return "", err
	}
	out, _, err := c.run(ctx, "rev-parse", "--verify", ref)
	if err != nil {
		return "", fmt.Errorf("resolve ref %s: %w", ref, err)
	}
	sha := strings.TrimSpace(out)
	if sha == "" {
		return "", fmt.Errorf("resolve ref %s: empty object", ref)
	}
	return sha, nil
}

func stripCredentials(raw string) string {
	scheme := strings.Index(raw, "://")
	if scheme < 0 {
		return raw
	}
	prefix, rest := raw[:scheme+3], raw[scheme+3:]
	at := strings.LastIndex(rest, "@")
	slash := strings.Index(rest, "/")
	if at >= 0 && (slash < 0 || at < slash) {
		rest = rest[at+1:]
	}
	return prefix + rest
}
