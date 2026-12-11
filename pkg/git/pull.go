// pull.go reads a pull request's files without checking anything out.
package git

import (
	"context"
	"fmt"
	"strconv"
)

// FetchPR downloads the head commit of a pull request from origin. No branch
// is created and the working tree is untouched.
func (c *Client) FetchPR(ctx context.Context, number int) error {
	if number <= 0 {
		return fmt.Errorf("%w: invalid pull request number", ErrForbidden)
	}
	if _, _, err := c.run(ctx, "fetch", "origin", "pull/"+strconv.Itoa(number)+"/head"); err != nil {
		return fmt.Errorf("fetch pull request %d: %w", number, err)
	}
	return nil
}

// ShowFile returns a file as it is in a commit.
func (c *Client) ShowFile(ctx context.Context, sha, path string) (string, error) {
	if err := checkHash(sha); err != nil {
		return "", err
	}
	clean, err := checkPath(path)
	if err != nil {
		return "", err
	}
	out, _, err := c.run(ctx, "show", sha+":"+clean)
	if err != nil {
		return "", fmt.Errorf("show %s: %w", clean, err)
	}
	return out, nil
}
