package gh

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const prViewFields = "number,title,state,isDraft,url,headRefName,headRefOid,baseRefName,reviewDecision,mergeable,statusCheckRollup"

type checkRollup struct {
	TypeName   string `json:"__typename"`
	Context    string `json:"context"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	State      string `json:"state"`
	DetailsURL string `json:"detailsUrl"`
	TargetURL  string `json:"targetUrl"`
	Link       string `json:"link"`
}

type prView struct {
	PullRequest
	StatusCheckRollup []checkRollup `json:"statusCheckRollup"`
	Author            struct {
		Login string `json:"login"`
	} `json:"author"`
}

func (p prView) pullRequest() *PullRequest {
	pr := p.PullRequest
	pr.Author = p.Author.Login
	for _, raw := range p.StatusCheckRollup {
		name := raw.Name
		if name == "" {
			name = raw.Context
		}
		status := raw.Status
		conclusion := raw.Conclusion
		if conclusion == "" {
			conclusion = raw.State
		}
		url := raw.DetailsURL
		if url == "" {
			url = raw.TargetURL
		}
		if url == "" {
			url = raw.Link
		}
		pr.Checks = append(pr.Checks, Check{
			Name: name, Status: status, Conclusion: conclusion, URL: url,
		})
	}
	return &pr
}

// PRView returns one pull request. An empty ref means the current branch.
func (c *Client) PRView(ctx context.Context, ref string) (*PullRequest, error) {
	args := []string{"pr", "view"}
	if strings.TrimSpace(ref) != "" {
		args = append(args, strings.TrimSpace(ref))
	}
	args = append(args, "--json", prViewFields)
	var wire prView
	if err := c.runJSON(ctx, &wire, args...); err != nil {
		return nil, err
	}
	return wire.pullRequest(), nil
}

// PRListOptions filters pull request lists.
type PRListOptions struct {
	State  string
	Author string
	Head   string
	Limit  int
}

// PRList lists pull requests, newest first.
func (c *Client) PRList(ctx context.Context, opts PRListOptions) ([]PullRequest, error) {
	state := strings.TrimSpace(opts.State)
	if state == "" {
		state = "open"
	}
	limit := opts.Limit
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	args := []string{"pr", "list", "--state", state, "--limit", strconv.Itoa(limit),
		"--json", "number,title,state,isDraft,url,headRefName,baseRefName,reviewDecision,mergeable,author"}
	if head := strings.TrimSpace(opts.Head); head != "" {
		args = append(args, "--head", head)
	}
	if author := strings.TrimSpace(opts.Author); author != "" {
		args = append(args, "--author", author)
	}
	var wire []prView
	if err := c.runJSON(ctx, &wire, args...); err != nil {
		return nil, err
	}
	out := make([]PullRequest, 0, len(wire))
	for _, item := range wire {
		out = append(out, *item.pullRequest())
	}
	return out, nil
}

// PRCreateOptions configures a new pull request.
type PRCreateOptions struct {
	Title     string
	Body      string
	Head      string
	Base      string
	Draft     bool
	Reviewers []string
	Labels    []string
}

// OpenPR returns the open pull request whose head is branch, or nil.
func (c *Client) OpenPR(ctx context.Context, branch string) (*PullRequest, error) {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return nil, nil
	}
	list, err := c.PRList(ctx, PRListOptions{State: "open", Head: branch, Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	return &list[0], nil
}

// PRCreate opens a pull request and returns its JSON view. The call is fully
// non-interactive: it names the repository, head owner, base and body so gh
// never prompts, even when the repository has several remotes or forks.
func (c *Client) PRCreate(ctx context.Context, opts PRCreateOptions) (*PullRequest, error) {
	if strings.TrimSpace(opts.Title) == "" {
		return nil, fmt.Errorf("%w: title is required", ErrForbidden)
	}
	slug, owner, err := c.originRepo(ctx)
	if err != nil {
		return nil, err
	}
	branch, err := c.headBranch(ctx, opts.Head)
	if err != nil {
		return nil, err
	}
	if existing, err := c.OpenPR(ctx, branch); err == nil && existing != nil {
		return existing, nil
	} else if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	args, cleanup, err := c.createArgs(ctx, opts, slug, owner, branch)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	if _, err := c.run(ctx, args...); err != nil {
		return nil, err
	}
	return c.PRView(ctx, branch)
}

// headBranch resolves the head once so the pre-check, create and view all use
// the same branch.
func (c *Client) headBranch(ctx context.Context, head string) (string, error) {
	branch := strings.TrimSpace(head)
	if branch == "" {
		branch = c.currentBranch(ctx)
	}
	if branch == "" {
		return "", fmt.Errorf("%w: head branch is required", ErrForbidden)
	}
	return branch, nil
}

// createArgs builds a fully specified gh pr create command. The body lives in
// a private file so it never appears in the process list.
func (c *Client) createArgs(ctx context.Context, opts PRCreateOptions, slug, owner, branch string) ([]string, func(), error) {
	head := branch
	if !strings.Contains(head, ":") {
		head = owner + ":" + branch
	}
	base := strings.TrimSpace(opts.Base)
	if base == "" {
		if name, err := c.DefaultBranch(ctx); err == nil {
			base = strings.TrimSpace(name)
		}
	}
	if base == "" {
		return nil, nil, fmt.Errorf("%w: base branch is required", ErrForbidden)
	}
	bodyFile, err := writeBodyFile(opts.Body)
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.Remove(bodyFile) }
	args := []string{
		"pr", "create", "--repo", slug, "--head", head,
		"--base", base, "--title", opts.Title, "--body-file", bodyFile,
	}
	if opts.Draft {
		args = append(args, "--draft")
	}
	for _, reviewer := range opts.Reviewers {
		if reviewer = strings.TrimSpace(reviewer); reviewer != "" {
			args = append(args, "--reviewer", reviewer)
		}
	}
	for _, label := range opts.Labels {
		if label = strings.TrimSpace(label); label != "" {
			args = append(args, "--label", label)
		}
	}
	return args, cleanup, nil
}

// writeBodyFile keeps the body out of the argv and in a private temporary file.
func writeBodyFile(body string) (string, error) {
	file, err := os.CreateTemp("", "koala-pr-*.md")
	if err != nil {
		return "", fmt.Errorf("create pull request body: %w", err)
	}
	name := file.Name()
	_, writeErr := file.WriteString(body)
	closeErr := file.Close()
	if writeErr != nil {
		_ = os.Remove(name)
		return "", fmt.Errorf("write pull request body: %w", writeErr)
	}
	if closeErr != nil {
		_ = os.Remove(name)
		return "", fmt.Errorf("close pull request body: %w", closeErr)
	}
	if err := os.Chmod(name, 0o600); err != nil {
		_ = os.Remove(name)
		return "", fmt.Errorf("secure pull request body: %w", err)
	}
	return name, nil
}

// PRChecks returns the checks for one pull request.
func (c *Client) PRChecks(ctx context.Context, number int) ([]Check, error) {
	var wire []struct {
		Name   string `json:"name"`
		State  string `json:"state"`
		Bucket string `json:"bucket"`
		Link   string `json:"link"`
	}
	args := []string{"pr", "checks", strconv.Itoa(number), "--json", "name,state,bucket,link"}
	if err := c.runJSON(ctx, &wire, args...); err != nil {
		return nil, err
	}
	checks := make([]Check, 0, len(wire))
	for _, item := range wire {
		checks = append(checks, Check{Name: item.Name, Status: item.State, Conclusion: item.Bucket, URL: item.Link})
	}
	return checks, nil
}

// PRDiff returns the unified diff of a pull request.
func (c *Client) PRDiff(ctx context.Context, number int) (string, error) {
	return c.run(ctx, "pr", "diff", strconv.Itoa(number))
}

// PRMerge merges a pull request. method is squash, merge, or rebase.
func (c *Client) PRMerge(ctx context.Context, number int, method string, deleteBranch bool) error {
	flag, err := mergeFlag(method)
	if err != nil {
		return err
	}
	args := []string{"pr", "merge", strconv.Itoa(number), flag}
	if deleteBranch {
		args = append(args, "--delete-branch")
	}
	_, err = c.run(ctx, args...)
	return err
}

func mergeFlag(method string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(method)) {
	case "", "squash":
		return "--squash", nil
	case "merge":
		return "--merge", nil
	case "rebase":
		return "--rebase", nil
	default:
		return "", fmt.Errorf("%w: merge method %q (use squash, merge, or rebase)", ErrForbidden, method)
	}
}

// PRComment posts a discussion comment on a pull request.
func (c *Client) PRComment(ctx context.Context, number int, body string) error {
	if strings.TrimSpace(body) == "" {
		return fmt.Errorf("%w: comment body is required", ErrForbidden)
	}
	_, err := c.run(ctx, "pr", "comment", strconv.Itoa(number), "--body", body)
	return err
}

// PRReady marks a draft pull request as ready for review.
func (c *Client) PRReady(ctx context.Context, number int) error {
	_, err := c.run(ctx, "pr", "ready", strconv.Itoa(number))
	return err
}

// DefaultBranch returns the repository's default branch on GitHub.
func (c *Client) DefaultBranch(ctx context.Context) (string, error) {
	var wire struct {
		DefaultBranchRef struct {
			Name string `json:"name"`
		} `json:"defaultBranchRef"`
	}
	if err := c.runJSON(ctx, &wire, "repo", "view", "--json", "defaultBranchRef"); err != nil {
		return "", err
	}
	if wire.DefaultBranchRef.Name == "" {
		return "", fmt.Errorf("%w: default branch is unknown", ErrNotFound)
	}
	return wire.DefaultBranchRef.Name, nil
}
