// review.go reads what a review needs and posts one. Posting goes to the
// reviews endpoint, the only POST the allowlist accepts.
package gh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// PRFile is one file changed by a pull request.
type PRFile struct {
	Path         string `json:"filename"`
	PreviousPath string `json:"previous_filename"`
	Status       string `json:"status"`
	Additions    int    `json:"additions"`
	Deletions    int    `json:"deletions"`
}

// PRMeta describes a pull request for review.
type PRMeta struct {
	Number       int
	Title        string
	Body         string
	Author       string
	Base         string
	Head         string
	HeadSHA      string
	IsDraft      bool
	Labels       []string
	LinkedIssues []int
}

// Review events accepted by GitHub.
const (
	EventComment        = "COMMENT"
	EventRequestChanges = "REQUEST_CHANGES"
	EventApprove        = "APPROVE"
	reviewsEndpoint     = "repos/%s/pulls/%d/reviews"
)

// LineComment is one inline review comment.
type LineComment struct {
	Path      string `json:"path"`
	Line      int    `json:"line"`
	Side      string `json:"side"`
	StartLine int    `json:"start_line,omitempty"`
	StartSide string `json:"start_side,omitempty"`
	Body      string `json:"body"`
}

// Review is the body of a review submission.
type Review struct {
	CommitID string        `json:"commit_id"`
	Event    string        `json:"event"`
	Body     string        `json:"body"`
	Comments []LineComment `json:"comments"`
}

// PRMeta returns the description of a pull request.
func (c *Client) PRMeta(ctx context.Context, number int) (PRMeta, error) {
	var wire struct {
		Number  int    `json:"number"`
		Title   string `json:"title"`
		Body    string `json:"body"`
		Base    string `json:"baseRefName"`
		Head    string `json:"headRefName"`
		HeadSHA string `json:"headRefOid"`
		IsDraft bool   `json:"isDraft"`
		Author  struct {
			Login string `json:"login"`
		} `json:"author"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
		Issues []struct {
			Number int `json:"number"`
		} `json:"closingIssuesReferences"`
	}
	err := c.runJSON(ctx, &wire, "pr", "view", strconv.Itoa(number), "--json",
		"number,title,body,author,baseRefName,headRefName,headRefOid,isDraft,labels,closingIssuesReferences")
	if err != nil {
		return PRMeta{}, err
	}
	meta := PRMeta{
		Number: wire.Number, Title: wire.Title, Body: wire.Body, Author: wire.Author.Login,
		Base: wire.Base, Head: wire.Head, HeadSHA: wire.HeadSHA, IsDraft: wire.IsDraft,
	}
	for _, label := range wire.Labels {
		meta.Labels = append(meta.Labels, label.Name)
	}
	for _, issue := range wire.Issues {
		meta.LinkedIssues = append(meta.LinkedIssues, issue.Number)
	}
	return meta, nil
}

func (c *Client) slug(ctx context.Context) (string, error) {
	repo, err := c.Repo(ctx)
	if err != nil {
		return "", err
	}
	slug := strings.TrimSpace(repo.NameWithOwner)
	if slug == "" {
		return "", fmt.Errorf("%w: gh repo view returned no name", ErrNotGitHub)
	}
	return slug, nil
}

// PRFiles lists the changed files, across every page.
func (c *Client) PRFiles(ctx context.Context, number int) ([]PRFile, error) {
	slug, err := c.slug(ctx)
	if err != nil {
		return nil, err
	}
	out, err := c.run(ctx, "api", "--method", "GET", "--paginate", fmt.Sprintf("repos/%s/pulls/%d/files", slug, number))
	if err != nil {
		return nil, err
	}
	// Depending on the gh version, pages arrive as one array or several.
	var files []PRFile
	decoder := json.NewDecoder(strings.NewReader(out))
	for {
		var page []PRFile
		if err := decoder.Decode(&page); errors.Is(err, io.EOF) {
			return files, nil
		} else if err != nil {
			return nil, fmt.Errorf("decode pull request files: %w", err)
		}
		files = append(files, page...)
	}
}

// CreateReview posts a review and returns its URL.
func (c *Client) CreateReview(ctx context.Context, number int, review Review) (string, error) {
	switch review.Event {
	case EventComment, EventRequestChanges, EventApprove:
	default:
		return "", fmt.Errorf("%w: review event %q", ErrForbidden, review.Event)
	}
	slug, err := c.slug(ctx)
	if err != nil {
		return "", err
	}
	if review.Comments == nil {
		review.Comments = []LineComment{}
	}
	body, err := json.Marshal(review)
	if err != nil {
		return "", fmt.Errorf("encode review: %w", err)
	}
	out, err := c.runInput(ctx, string(body), "api", "--method", "POST", fmt.Sprintf(reviewsEndpoint, slug, number), "--input", "-")
	if err != nil {
		// GitHub explains rejected lines in the response body.
		if detail := strings.TrimSpace(out); detail != "" {
			return "", fmt.Errorf("%w: %s", err, detail)
		}
		return "", err
	}
	var wire struct {
		URL string `json:"html_url"`
	}
	_ = json.Unmarshal([]byte(out), &wire) // the review exists even if gh printed something else
	return wire.URL, nil
}

// ReviewRequested counts open pull requests waiting for this user's review.
func (c *Client) ReviewRequested(ctx context.Context) (int, error) {
	var wire []struct {
		Number int `json:"number"`
	}
	err := c.runJSON(ctx, &wire, "pr", "list", "--search", "review-requested:@me", "--state", "open", "--limit", "100", "--json", "number")
	return len(wire), err
}
