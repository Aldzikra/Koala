// api.go reads pull request comments through gh api, staying on the review and
// discussion comment paths.
package gh

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// RepoView returns the GitHub repository name and default branch.
type RepoView struct {
	NameWithOwner    string `json:"nameWithOwner"`
	DefaultBranchRef struct {
		Name string `json:"name"`
	} `json:"defaultBranchRef"`
}

// Repo returns the repository identity gh resolves from the remote.
func (c *Client) Repo(ctx context.Context) (RepoView, error) {
	var repo RepoView
	if err := c.runJSON(ctx, &repo, "repo", "view", "--json", "nameWithOwner,defaultBranchRef"); err != nil {
		return RepoView{}, err
	}
	return repo, nil
}

// AuthStatus reports whether gh has a usable login.
func (c *Client) AuthStatus(ctx context.Context) error {
	_, err := c.run(ctx, "auth", "status")
	return err
}

// ReviewComments returns review comments and discussion comments grouped by
// pull request.
func (c *Client) ReviewComments(ctx context.Context, number int) ([]ReviewComment, error) {
	repo, err := c.Repo(ctx)
	if err != nil {
		return nil, err
	}
	slug := strings.TrimSpace(repo.NameWithOwner)
	if slug == "" {
		return nil, fmt.Errorf("%w: gh repo view returned no name", ErrNotGitHub)
	}
	review, err := c.reviewComments(ctx, slug, number)
	if err != nil {
		return nil, err
	}
	discussion, err := c.issueComments(ctx, slug, number)
	if err != nil {
		return nil, err
	}
	return append(review, discussion...), nil
}

func (c *Client) reviewComments(ctx context.Context, slug string, number int) ([]ReviewComment, error) {
	var wire []struct {
		User struct {
			Login string `json:"login"`
		} `json:"user"`
		Path string `json:"path"`
		Line int    `json:"line"`
		Body string `json:"body"`
		URL  string `json:"html_url"`
	}
	path := fmt.Sprintf("repos/%s/pulls/%d/comments", slug, number)
	if err := c.runJSON(ctx, &wire, "api", "--method", "GET", path); err != nil {
		return nil, err
	}
	out := make([]ReviewComment, 0, len(wire))
	for _, item := range wire {
		out = append(out, ReviewComment{
			Author: item.User.Login, Path: item.Path, Line: item.Line,
			Body: item.Body, URL: item.URL, Kind: "review",
		})
	}
	return out, nil
}

func (c *Client) issueComments(ctx context.Context, slug string, number int) ([]ReviewComment, error) {
	var wire []struct {
		User struct {
			Login string `json:"login"`
		} `json:"user"`
		Body string `json:"body"`
		URL  string `json:"html_url"`
	}
	path := fmt.Sprintf("repos/%s/issues/%d/comments", slug, number)
	if err := c.runJSON(ctx, &wire, "api", "--method", "GET", path); err != nil {
		return nil, err
	}
	out := make([]ReviewComment, 0, len(wire))
	for _, item := range wire {
		out = append(out, ReviewComment{
			Author: item.User.Login, Body: item.Body, URL: item.URL, Kind: "discussion",
		})
	}
	return out, nil
}

// PullRequestNumber parses a model-supplied PR number.
func PullRequestNumber(value string) (int, error) {
	number, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || number <= 0 {
		return 0, fmt.Errorf("%w: invalid pull request number %q", ErrForbidden, value)
	}
	return number, nil
}
