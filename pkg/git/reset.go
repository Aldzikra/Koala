// reset.go is the one path to git reset. Only the four modes git understands
// are accepted, and a target is always a validated ref.
package git

import (
	"context"
	"fmt"
	"strings"
)

// resetModes are the flags the wrapper exposes. Every other flag, including
// the quiet and path forms, is refused before git runs.
var resetModes = map[string]bool{
	"soft": true, "mixed": true, "hard": true, "keep": true,
}

// Reset runs git reset in one of the supported modes. With paths it performs
// the always-safe form `git reset -- <paths>`, which only changes the index.
func (c *Client) Reset(ctx context.Context, mode, target string, paths []string) error {
	if len(paths) > 0 {
		if mode != "" && mode != "mixed" {
			return fmt.Errorf("%w: a path reset can only be mixed", ErrForbidden)
		}
		if target != "" && target != "HEAD" {
			return fmt.Errorf("%w: a path reset cannot move HEAD", ErrForbidden)
		}
		clean, err := checkPaths(paths)
		if err != nil {
			return err
		}
		args := append([]string{"reset", "--"}, clean...)
		if _, _, err := c.run(ctx, args...); err != nil {
			return fmt.Errorf("reset paths: %w", err)
		}
		return nil
	}
	mode = strings.TrimSpace(mode)
	if mode == "" {
		mode = "mixed"
	}
	if !resetModes[mode] {
		return fmt.Errorf("%w: reset mode %q", ErrForbidden, mode)
	}
	if strings.TrimSpace(target) == "" {
		target = "HEAD"
	}
	if err := checkRef(target); err != nil {
		return err
	}
	if _, _, err := c.run(ctx, "reset", "--"+mode, target); err != nil {
		return fmt.Errorf("reset --%s %s: %w", mode, target, err)
	}
	return nil
}

// StashCreate records the index and working tree in a stash commit without
// touching either. An empty result means there was nothing to save.
func (c *Client) StashCreate(ctx context.Context) (string, error) {
	out, _, err := c.run(ctx, "stash", "create")
	if err != nil {
		return "", fmt.Errorf("stash create: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// StashApplyIndexed restores a stash commit and the index it saved. No stash
// entry is added or removed.
func (c *Client) StashApplyIndexed(ctx context.Context, sha string) error {
	if err := checkHash(sha); err != nil {
		return err
	}
	if _, _, err := c.run(ctx, "stash", "apply", "--index", sha); err != nil {
		return fmt.Errorf("restore worktree backup %s: %w", short(sha), err)
	}
	return nil
}
