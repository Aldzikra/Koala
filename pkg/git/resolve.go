// resolve.go holds the writes behind conflict resolution. Whole-file choices
// are only possible for conflicted paths.
package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func (c *Client) conflictedPath(ctx context.Context, path string) (string, error) {
	clean, err := checkPath(path)
	if err != nil {
		return "", err
	}
	files, err := c.ConflictFiles(ctx)
	if err != nil {
		return "", err
	}
	if !slices.Contains(files, clean) {
		return "", fmt.Errorf("%w: %s is not in conflict", ErrForbidden, clean)
	}
	return clean, nil
}

// ChooseSide resolves a conflicted path with one side's file and stages it.
// side is "ours", "theirs", or "delete".
func (c *Client) ChooseSide(ctx context.Context, path, side string) error {
	clean, err := c.conflictedPath(ctx, path)
	if err != nil {
		return err
	}
	switch side {
	case "ours", "theirs":
		if _, _, err := c.run(ctx, "checkout", "--"+side, "--", clean); err != nil {
			return fmt.Errorf("take %s of %s: %w", side, clean, err)
		}
		return c.Add(ctx, []string{clean})
	case "delete":
		// rm is otherwise limited to --cached; this path is conflicted.
		if _, _, err := c.execGit(ctx, "", "rm", "-q", "--", clean); err != nil {
			return fmt.Errorf("delete %s: %w", clean, err)
		}
		return nil
	}
	return fmt.Errorf("%w: side must be ours, theirs, or delete", ErrForbidden)
}

// StagedBlob returns the content staged for a path.
func (c *Client) StagedBlob(ctx context.Context, path string) (string, error) {
	clean, err := checkPath(path)
	if err != nil {
		return "", err
	}
	out, _, err := c.run(ctx, "show", ":0:"+clean)
	return out, err
}

// Sequence continues or aborts the operation in progress.
func (c *Client) Sequence(ctx context.Context, kind OperationKind, abort bool) (string, error) {
	flag := "--continue"
	if abort {
		flag = "--abort"
	}
	stdout, stderr, err := c.run(ctx, string(kind), flag)
	return strings.TrimSpace(stdout + stderr), err
}

// LogPath lists "hash subject" of the commits in from..to that touch path.
// Without from only the commit to is returned.
func (c *Client) LogPath(ctx context.Context, from, to, path string, limit int) ([]string, error) {
	if err := checkHash(to); err != nil {
		return nil, err
	}
	args := []string{"log", "--format=%h %s", "-n", strconv.Itoa(limit)}
	if from == "" {
		args = []string{"log", "--format=%h %s", "-n", "1", to}
	} else {
		if err := checkHash(from); err != nil {
			return nil, err
		}
		clean, err := checkPath(path)
		if err != nil {
			return nil, err
		}
		args = append(args, from+".."+to, "--", clean)
	}
	out, _, err := c.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	return nonEmptyLines(strings.TrimSpace(out)), nil
}

// BackupWorktree records the tracked files as they are now, even while the
// index has conflicts, which "stash create" cannot. A copy of the index is
// used, so nothing the user sees changes.
func (c *Client) BackupWorktree(ctx context.Context, label string) (string, error) {
	temp, err := c.copyIndex(ctx)
	if err != nil {
		return "", fmt.Errorf("backup: %w", err)
	}
	defer func() { _ = os.Remove(temp) }()
	withIndex := func(args ...string) (string, error) {
		cmd := c.command(ctx, args...)
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+temp)
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	if _, err := withIndex("add", "-u"); err != nil {
		return "", fmt.Errorf("backup: %w", err)
	}
	tree, err := withIndex("write-tree")
	if err != nil {
		return "", fmt.Errorf("backup: %w", err)
	}
	sha, err := withIndex("commit-tree", tree, "-p", "HEAD", "-m", "koala backup "+label)
	if err != nil {
		return "", fmt.Errorf("backup: %w", err)
	}
	return c.RecordBackup(ctx, label, sha)
}

func (c *Client) copyIndex(ctx context.Context) (path string, err error) {
	index, err := c.GitPath(ctx, "index")
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(index) {
		index = filepath.Join(c.repoRoot, index)
	}
	source, err := os.Open(index) //nolint:gosec // the index of this repository
	if err != nil {
		return "", err
	}
	defer func() { _ = source.Close() }()
	target, err := os.CreateTemp("", "koala-index-*")
	if err != nil {
		return "", err
	}
	_, copyErr := io.Copy(target, source)
	return target.Name(), errors.Join(copyErr, target.Close())
}
