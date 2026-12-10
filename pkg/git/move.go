// move.go renames tracked files with git mv so the index stays consistent.
package git

import (
	"context"
	"fmt"
)

// Move renames one path inside the repository with git mv.
func (c *Client) Move(ctx context.Context, from, to string) error {
	src, err := checkPath(from)
	if err != nil {
		return err
	}
	dst, err := checkPath(to)
	if err != nil {
		return err
	}
	if src == dst {
		return fmt.Errorf("%w: rename source and target are the same", ErrForbidden)
	}
	_, _, err = c.run(ctx, "mv", "--", src, dst)
	if err != nil {
		return fmt.Errorf("git mv %s %s: %w", src, dst, err)
	}
	return nil
}
