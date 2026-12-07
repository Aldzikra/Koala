// conflict.go lists conflicted paths and reads their stage blobs and marker
// blocks.
package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ConflictFiles lists paths with unmerged index entries.
func (c *Client) ConflictFiles(ctx context.Context) ([]string, error) {
	out, _, err := c.run(ctx, "ls-files", "-u")
	if err != nil {
		return nil, fmt.Errorf("list conflicts: %w", err)
	}
	seen := make(map[string]bool)
	var paths []string
	for _, line := range nonEmptyLines(out) {
		_, path, ok := strings.Cut(line, "\t")
		if !ok || path == "" || seen[path] {
			continue
		}
		seen[path] = true
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths, nil
}

// ConflictStages returns the base, ours and theirs blobs for a conflicted path.
// Missing stages are returned as empty strings rather than errors.
func (c *Client) ConflictStages(ctx context.Context, path string) (base, ours, theirs string, err error) {
	p, err := checkPath(path)
	if err != nil {
		return "", "", "", err
	}
	stage := func(n int) string {
		out, _, showErr := c.run(ctx, "show", fmt.Sprintf(":%d:%s", n, p))
		if showErr != nil {
			return ""
		}
		return out
	}
	return stage(1), stage(2), stage(3), nil
}

// ConflictBlocks counts conflict marker blocks in a working-tree file.
func (c *Client) ConflictBlocks(ctx context.Context, path string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	p, err := checkPath(path)
	if err != nil {
		return 0, err
	}
	data, err := os.ReadFile(filepath.Join(c.repoRoot, p)) //nolint:gosec // path was sandboxed by checkPath
	if err != nil {
		return 0, fmt.Errorf("read conflict file %s: %w", p, err)
	}
	blocks := 0
	for _, line := range splitLines(string(data)) {
		if strings.HasPrefix(line, "<<<<<<<") {
			blocks++
		}
	}
	return blocks, nil
}
