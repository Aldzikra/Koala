// stash.go creates, lists, shows, applies, and drops stash entries.
package git

import (
	"context"
	"fmt"
	"strings"
)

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

// StashList returns stash entries, newest first.
func (c *Client) StashList(ctx context.Context) ([]StashEntry, error) {
	out, _, err := c.run(ctx, "stash", "list", "--format=%gd%x1f%s")
	if err != nil {
		return nil, fmt.Errorf("stash list: %w", err)
	}
	var entries []StashEntry
	for _, line := range nonEmptyLines(strings.TrimSpace(out)) {
		ref, message, _ := strings.Cut(line, "\x1f")
		entries = append(entries, StashEntry{Ref: ref, Message: message})
	}
	return entries, nil
}

// StashShow returns the patch for a stash entry.
func (c *Client) StashShow(ctx context.Context, ref string) (string, error) {
	if err := checkRef(ref); err != nil {
		return "", err
	}
	out, _, err := c.run(ctx, "stash", "show", "-p", ref)
	if err != nil {
		return "", fmt.Errorf("stash show %s: %w", ref, err)
	}
	return out, nil
}

// StashApply applies a stash entry, optionally dropping it (pop).
func (c *Client) StashApply(ctx context.Context, ref string, pop bool) error {
	if err := checkRef(ref); err != nil {
		return err
	}
	action := "apply"
	if pop {
		action = "pop"
	}
	_, _, err := c.run(ctx, "stash", action, ref)
	if err != nil {
		return fmt.Errorf("stash %s %s: %w", action, ref, err)
	}
	return nil
}

// StashDrop removes a stash entry.
func (c *Client) StashDrop(ctx context.Context, ref string) error {
	if err := checkRef(ref); err != nil {
		return err
	}
	_, _, err := c.run(ctx, "stash", "drop", ref)
	if err != nil {
		return fmt.Errorf("stash drop %s: %w", ref, err)
	}
	return nil
}
