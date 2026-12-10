// audit.go holds the read-only queries the security audit needs, plus the one
// index change it may make: untracking a file without touching it on disk.
package git

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

// HistoryMarker prefixes the commit hash line in StreamHistory output.
const HistoryMarker = "\x01"

// diffShape keeps diff output parseable whatever the user configured.
var diffShape = []string{"--unified=0", "--no-color", "--no-ext-diff", "--no-textconv", "--src-prefix=a/", "--dst-prefix=b/"}

func (c *Client) paths(ctx context.Context, args ...string) ([]string, error) {
	out, _, err := c.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	return splitNUL(out), nil
}

func splitNUL(out string) []string {
	var paths []string
	for _, path := range strings.Split(out, "\x00") {
		if path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}

// TrackedFiles lists every path in the index.
func (c *Client) TrackedFiles(ctx context.Context) ([]string, error) {
	return c.paths(ctx, "ls-files", "-z")
}

// UntrackedFiles lists untracked paths that no ignore rule covers, which is
// what "git add ." would pick up.
func (c *Client) UntrackedFiles(ctx context.Context) ([]string, error) {
	return c.paths(ctx, "ls-files", "-z", "--others", "--exclude-standard")
}

// StagedFiles lists paths the next commit adds or changes. Deletions are left
// out so that untracking a secret file is never reported as adding it.
func (c *Client) StagedFiles(ctx context.Context) ([]string, error) {
	return c.paths(ctx, "diff", "--cached", "--name-only", "-z", "--diff-filter=ACMR")
}

// ContentDiff returns a zero-context diff of the index or the working tree.
func (c *Client) ContentDiff(ctx context.Context, staged bool) (string, error) {
	args := []string{"diff"}
	if staged {
		args = append(args, "--cached")
	}
	out, _, err := c.run(ctx, append(args, diffShape...)...)
	return out, err
}

// IgnoredPaths reports which of paths the ignore rules cover, whether or not
// the paths exist or are tracked.
func (c *Client) IgnoredPaths(ctx context.Context, paths []string) (map[string]bool, error) {
	ignored := make(map[string]bool)
	if len(paths) == 0 {
		return ignored, nil
	}
	out, _, err := c.runInput(ctx, strings.Join(paths, "\x00")+"\x00", "check-ignore", "-z", "--stdin", "--no-index")
	if err != nil {
		// Exit status 1 only means that nothing matched.
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return ignored, nil
		}
		return nil, fmt.Errorf("check-ignore: %w", err)
	}
	for _, path := range splitNUL(out) {
		ignored[path] = true
	}
	return ignored, nil
}

// StreamHistory feeds the patch of the newest limit commits to fn line by line,
// so a long history is never held in memory.
func (c *Client) StreamHistory(ctx context.Context, limit int, fn func(line string)) error {
	args := append([]string{"log", "--all", "-p", "--max-count=" + strconv.Itoa(limit), "--format=%x01%h"}, diffShape...)
	if err := validateArgs(args); err != nil {
		return err
	}
	cmd := c.command(ctx, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("history pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start git log: %w", err)
	}
	reader := bufio.NewReader(stdout)
	for {
		line, readErr := reader.ReadString('\n')
		if line != "" {
			fn(strings.TrimSuffix(line, "\n"))
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				_ = cmd.Process.Kill()
			}
			break
		}
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("git log: %w", err)
	}
	return nil
}

// OnRemote reports whether any remote-tracking branch has a commit touching
// path, which means the content has already left this machine.
func (c *Client) OnRemote(ctx context.Context, path string) bool {
	out, _, err := c.run(ctx, "log", "--remotes", "--max-count=1", "--format=%h", "--", path)
	return err == nil && strings.TrimSpace(out) != ""
}

// GitPath resolves a file inside the git directory, honouring worktrees and
// core.hooksPath. The result may be relative to the repository root.
func (c *Client) GitPath(ctx context.Context, name string) (string, error) {
	out, _, err := c.run(ctx, "rev-parse", "--git-path", name)
	if err != nil {
		return "", fmt.Errorf("git path %s: %w", name, err)
	}
	return strings.TrimSpace(out), nil
}

// RemoveCached stops tracking paths. The files stay on disk.
func (c *Client) RemoveCached(ctx context.Context, paths []string) error {
	clean, err := checkPaths(paths)
	if err != nil {
		return err
	}
	if len(clean) == 0 {
		return fmt.Errorf("%w: no paths to untrack", ErrForbidden)
	}
	if _, _, err := c.run(ctx, append([]string{"rm", "--cached", "--"}, clean...)...); err != nil {
		return fmt.Errorf("untrack: %w", err)
	}
	return nil
}
