// undo.go holds the narrow state reads and writes behind /undo. None of them
// discards working tree content.
package git

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

var hashPattern = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

func checkHash(sha string) error {
	if !hashPattern.MatchString(sha) {
		return fmt.Errorf("%w: invalid object name %q", ErrForbidden, sha)
	}
	return nil
}

// BranchTips maps every local branch to its commit.
func (c *Client) BranchTips(ctx context.Context) (map[string]string, error) {
	out, _, err := c.run(ctx, "for-each-ref", "refs/heads", "--format=%(refname:lstrip=2) %(objectname)")
	if err != nil {
		return nil, fmt.Errorf("list branch tips: %w", err)
	}
	tips := make(map[string]string)
	for _, line := range nonEmptyLines(strings.TrimSpace(out)) {
		name, sha, _ := strings.Cut(line, " ")
		tips[name] = sha
	}
	return tips, nil
}

// SetBranch moves, creates, or (with an empty sha) deletes a branch ref, only
// while it still points at old. The index and working tree are untouched.
func (c *Client) SetBranch(ctx context.Context, name, sha, old string) error {
	if err := checkRef(name); err != nil {
		return err
	}
	for _, h := range []string{sha, old} {
		if h != "" {
			if err := checkHash(h); err != nil {
				return err
			}
		}
	}
	ref := "refs/heads/" + name
	args := []string{"update-ref", ref, sha, old}
	if sha == "" {
		args = []string{"update-ref", "-d", ref, old}
	}
	if _, _, err := c.run(ctx, args...); err != nil {
		return fmt.Errorf("update branch %s: %w", name, err)
	}
	return nil
}

// unmergedPrefix marks an index entry made of conflict stages, written as
// "u:mode hash stage;" for each stage present.
const unmergedPrefix = "u:"

// IndexEntries maps every index path to "mode hash", or to its conflict stages
// when unmerged, which the second result also reports.
func (c *Client) IndexEntries(ctx context.Context) (map[string]string, bool, error) {
	out, _, err := c.run(ctx, "ls-files", "-s", "-z", "--full-name")
	if err != nil {
		return nil, false, fmt.Errorf("read index: %w", err)
	}
	entries, unmerged := make(map[string]string), false
	for _, record := range splitNUL(out) {
		meta, path, _ := strings.Cut(record, "\t")
		fields := strings.Fields(meta)
		if len(fields) != 3 {
			continue
		}
		if fields[2] == "0" {
			entries[path] = fields[0] + " " + fields[1]
			continue
		}
		unmerged = true
		if entries[path] == "" {
			entries[path] = unmergedPrefix
		}
		entries[path] += strings.Join(fields, " ") + ";"
	}
	return entries, unmerged, nil
}

// SetIndexEntry writes one entry as returned by IndexEntries, or removes the
// path from the index when entry is empty. The file on disk is untouched.
func (c *Client) SetIndexEntry(ctx context.Context, path, entry string) error {
	clean, err := checkPath(path)
	if err != nil {
		return err
	}
	if stages, ok := strings.CutPrefix(entry, unmergedPrefix); ok {
		return c.setStages(ctx, clean, stages)
	}
	args := []string{"update-index", "--force-remove", "--", clean}
	if entry != "" {
		mode, sha, _ := strings.Cut(entry, " ")
		if err := checkHash(sha); err != nil {
			return err
		}
		args = []string{"update-index", "--add", "--cacheinfo", mode + "," + sha + "," + clean}
	}
	if _, _, err := c.run(ctx, args...); err != nil {
		return fmt.Errorf("restore index entry %s: %w", clean, err)
	}
	return nil
}

// setStages puts a path back into its conflicted state.
func (c *Client) setStages(ctx context.Context, path, stages string) error {
	if strings.ContainsAny(path, "\n\t") {
		return fmt.Errorf("%w: invalid path %q", ErrForbidden, path)
	}
	var info strings.Builder
	for _, stage := range strings.Split(strings.TrimSuffix(stages, ";"), ";") {
		fields := strings.Fields(stage)
		if len(fields) != 3 || checkHash(fields[1]) != nil {
			return fmt.Errorf("%w: invalid index stage %q", ErrForbidden, stage)
		}
		if info.Len() == 0 {
			fmt.Fprintf(&info, "0 %s\t%s\n", strings.Repeat("0", len(fields[1])), path)
		}
		fmt.Fprintf(&info, "%s\t%s\n", stage, path)
	}
	if _, _, err := c.runInput(ctx, info.String(), "update-index", "--index-info"); err != nil {
		return fmt.Errorf("restore conflict of %s: %w", path, err)
	}
	return nil
}

// Stashes returns the stash commits, newest first, with their messages.
func (c *Client) Stashes(ctx context.Context) ([]LogEntry, error) {
	out, _, err := c.run(ctx, "stash", "list", "--format=%H%x1f%gs")
	if err != nil {
		return nil, fmt.Errorf("stash list: %w", err)
	}
	var entries []LogEntry
	for _, line := range nonEmptyLines(strings.TrimSpace(out)) {
		sha, message, _ := strings.Cut(line, "\x1f")
		entries = append(entries, LogEntry{Hash: sha, Message: message})
	}
	return entries, nil
}

// StashStore puts an existing stash commit back on top of the stash list.
func (c *Client) StashStore(ctx context.Context, sha, message string) error {
	if err := checkHash(sha); err != nil {
		return err
	}
	if _, _, err := c.run(ctx, "stash", "store", "-m", message, sha); err != nil {
		return fmt.Errorf("stash store: %w", err)
	}
	return nil
}

// StashPopIndex pops the newest stash and restores what was staged.
func (c *Client) StashPopIndex(ctx context.Context) error {
	if _, _, err := c.run(ctx, "stash", "pop", "--index"); err != nil {
		return fmt.Errorf("stash pop: %w", err)
	}
	return nil
}

// Pushed reports whether any remote-tracking branch contains sha.
func (c *Client) Pushed(ctx context.Context, sha string) (bool, error) {
	if err := checkHash(sha); err != nil {
		return false, err
	}
	out, _, err := c.run(ctx, "for-each-ref", "--contains", sha, "refs/remotes", "--format=%(refname)")
	if err != nil {
		return false, fmt.Errorf("check remotes: %w", err)
	}
	return strings.TrimSpace(out) != "", nil
}

// IsAncestor reports whether commit a is reachable from commit b.
func (c *Client) IsAncestor(ctx context.Context, a, b string) (bool, error) {
	for _, h := range []string{a, b} {
		if err := checkHash(h); err != nil {
			return false, err
		}
	}
	_, _, err := c.run(ctx, "merge-base", "--is-ancestor", a, b)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

// CommitPaths lists the paths a commit changed.
func (c *Client) CommitPaths(ctx context.Context, sha string) ([]string, error) {
	if err := checkHash(sha); err != nil {
		return nil, err
	}
	return c.paths(ctx, "diff-tree", "--no-commit-id", "--name-only", "--root", "-r", "-z", sha)
}

// Revert creates a commit that reverses sha. A conflicting revert is aborted.
func (c *Client) Revert(ctx context.Context, sha string) error {
	if err := checkHash(sha); err != nil {
		return err
	}
	if _, _, err := c.run(ctx, "revert", "--no-edit", sha); err != nil {
		_, _, abortErr := c.run(ctx, "revert", "--abort")
		return errors.Join(fmt.Errorf("revert %s: %w", sha[:7], err), abortErr)
	}
	return nil
}
