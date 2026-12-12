package gh

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// originRepo resolves the GitHub owner and repository from the origin remote,
// so gh pr create never has to ask which repository or fork to use. It falls
// back to gh repo view when origin is missing or not a GitHub URL.
func (c *Client) originRepo(ctx context.Context) (slug, owner string, err error) {
	if out, runErr := c.gitOutput(ctx, "remote", "get-url", "origin"); runErr == nil {
		if slug, owner, ok := parseGitHubRemote(out); ok {
			return slug, owner, nil
		}
	}
	repo, viewErr := c.Repo(ctx)
	if viewErr != nil {
		if err == nil {
			err = viewErr
		}
		return "", "", err
	}
	slug = strings.TrimSpace(repo.NameWithOwner)
	owner, repoName, _ := strings.Cut(slug, "/")
	if !validGitHubPart(owner) || !validGitHubPart(repoName) {
		return "", "", fmt.Errorf("%w: gh repo view returned no repository", ErrNotGitHub)
	}
	return slug, owner, nil
}

// currentBranch reads HEAD directly; it never prompts.
func (c *Client) currentBranch(ctx context.Context) string {
	out, err := c.gitOutput(ctx, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func (c *Client) gitOutput(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...) // #nosec G204 -- fixed argument list, no shell
	cmd.Dir = c.repoRoot
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// parseGitHubRemote extracts owner/repo from the common GitHub remote forms.
func parseGitHubRemote(raw string) (slug, owner string, ok bool) {
	raw = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), ".git"))
	if raw == "" {
		return "", "", false
	}
	var path string
	switch {
	case strings.HasPrefix(raw, "git@"):
		_, after, found := strings.Cut(raw, ":")
		if !found {
			return "", "", false
		}
		path = after
	case strings.HasPrefix(raw, "ssh://"):
		path = strings.TrimPrefix(raw, "ssh://")
		if at := strings.IndexByte(path, '@'); at >= 0 {
			path = path[at+1:]
		}
		if slash := strings.IndexByte(path, '/'); slash >= 0 {
			path = path[slash+1:]
		}
	case strings.HasPrefix(raw, "https://"), strings.HasPrefix(raw, "http://"):
		path = raw[strings.Index(raw, "://")+3:]
		if slash := strings.IndexByte(path, '/'); slash >= 0 {
			path = path[slash+1:]
		}
	default:
		if strings.HasPrefix(raw, "github.com/") {
			path = strings.TrimPrefix(raw, "github.com/")
		}
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 2 {
		return "", "", false
	}
	owner, repo := parts[len(parts)-2], parts[len(parts)-1]
	if !validGitHubPart(owner) || !validGitHubPart(repo) {
		return "", "", false
	}
	return owner + "/" + repo, owner, true
}

// validGitHubPart rejects values that would be parsed as a gh flag or that
// cannot be a GitHub owner/repository name.
func validGitHubPart(part string) bool {
	if part == "" || part[0] == '-' || part[0] == '.' {
		return false
	}
	for _, r := range part {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}
