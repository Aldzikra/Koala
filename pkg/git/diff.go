// diff.go reads diffs, per-file statistics, hunks, and applies patches to the
// index.
package git

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// Diff returns git diff.
func (c *Client) Diff(ctx context.Context, staged bool) (string, error) {
	args := []string{"diff"}
	if staged {
		args = append(args, "--staged")
	}
	out, _, err := c.run(ctx, args...)
	if err != nil {
		return "", err
	}
	return out, nil
}

// DiffFile returns the diff for one path.
func (c *Client) DiffFile(ctx context.Context, path string, staged bool) (string, error) {
	p, err := checkPath(path)
	if err != nil {
		return "", err
	}
	args := []string{"diff"}
	if staged {
		args = append(args, "--cached")
	}
	args = append(args, "--", p)
	out, _, err := c.run(ctx, args...)
	if err != nil {
		return "", fmt.Errorf("diff %s: %w", p, err)
	}
	return out, nil
}

// DiffNumstat returns per-file change counts and statuses. Binary files report
// Added and Deleted as zero with Binary set.
func (c *Client) DiffNumstat(ctx context.Context, staged bool) ([]FileStat, error) {
	flags := []string{}
	if staged {
		flags = append(flags, "--cached")
	}

	nameArgs := append([]string{"diff", "--name-status", "-z"}, flags...)
	nameOut, _, err := c.run(ctx, nameArgs...)
	if err != nil {
		return nil, fmt.Errorf("diff name-status: %w", err)
	}
	stats := parseNameStatus(nameOut)

	numArgs := append([]string{"diff", "--numstat", "-z"}, flags...)
	numOut, _, err := c.run(ctx, numArgs...)
	if err != nil {
		return nil, fmt.Errorf("diff numstat: %w", err)
	}
	counts := parseNumstat(numOut)

	applyNumstat(stats, counts)
	return stats, nil
}

// DiffRangeNumstat returns per-file change counts for a revision range such as
// main..HEAD. It never touches the index or the working tree.
func (c *Client) DiffRangeNumstat(ctx context.Context, rangeSpec string) ([]FileStat, error) {
	if err := checkRange(rangeSpec); err != nil {
		return nil, err
	}
	nameOut, _, err := c.run(ctx, "diff", "--name-status", "-z", rangeSpec, "--")
	if err != nil {
		return nil, fmt.Errorf("diff range name-status: %w", err)
	}
	stats := parseNameStatus(nameOut)

	numOut, _, err := c.run(ctx, "diff", "--numstat", "-z", rangeSpec, "--")
	if err != nil {
		return nil, fmt.Errorf("diff range numstat: %w", err)
	}
	counts := parseNumstat(numOut)
	applyNumstat(stats, counts)
	return stats, nil
}

type numstatCount struct {
	Added   int
	Deleted int
	Binary  bool
}

func parseNameStatus(out string) []FileStat {
	parts := strings.Split(out, "\x00")
	stats := make([]FileStat, 0, len(parts))
	for i := 0; i < len(parts); i++ {
		code := strings.TrimSpace(parts[i])
		if code == "" {
			continue
		}
		status := normalizeStatus(code)
		if status == "R" {
			if i+2 >= len(parts) {
				break
			}
			oldPath, newPath := parts[i+1], parts[i+2]
			i += 2
			stats = append(stats, FileStat{Path: newPath, OldPath: oldPath, Status: status})
			continue
		}
		if i+1 >= len(parts) {
			break
		}
		path := parts[i+1]
		i++
		stats = append(stats, FileStat{Path: path, Status: status})
	}
	return stats
}

func normalizeStatus(code string) string {
	switch code[0] {
	case 'A':
		return "A"
	case 'D':
		return "D"
	case 'R':
		return "R"
	default:
		return "M"
	}
}

func parseNumstat(out string) map[string]numstatCount {
	parts := strings.Split(out, "\x00")
	counts := make(map[string]numstatCount)
	for i := 0; i < len(parts); i++ {
		chunk := parts[i]
		if chunk == "" {
			continue
		}
		fields := strings.SplitN(chunk, "\t", 3)
		if len(fields) < 2 {
			continue
		}
		added, deleted := fields[0], fields[1]
		path := ""
		if len(fields) == 3 && fields[2] != "" {
			path = fields[2]
		} else {
			// A rename is encoded as counts, an empty path, then old and new.
			if i+2 >= len(parts) {
				continue
			}
			path = parts[i+2]
			i += 2
		}
		entry := numstatCount{Binary: added == "-" || deleted == "-"}
		if !entry.Binary {
			entry.Added, _ = strconv.Atoi(added)
			entry.Deleted, _ = strconv.Atoi(deleted)
		}
		counts[path] = entry
	}
	return counts
}

// Hunks splits a one-file unified diff into independently applicable patches.
func (c *Client) Hunks(ctx context.Context, path string, staged bool) ([]Hunk, error) {
	p, err := checkPath(path)
	if err != nil {
		return nil, err
	}
	args := []string{"diff", "-U3"}
	if staged {
		args = append(args, "--cached")
	}
	args = append(args, "--", p)
	out, _, err := c.run(ctx, args...)
	if err != nil {
		return nil, fmt.Errorf("diff %s: %w", p, err)
	}
	return splitHunks(out), nil
}

func splitHunks(diff string) []Hunk {
	lines := strings.SplitAfter(diff, "\n")
	var header strings.Builder
	var hunks []Hunk
	var current strings.Builder
	currentHeader := ""
	inHunk := false

	flush := func() {
		if !inHunk {
			return
		}
		hunks = append(hunks, Hunk{
			Index:  len(hunks),
			Header: currentHeader,
			Patch:  header.String() + current.String(),
		})
		current.Reset()
	}

	for _, line := range lines {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "@@") {
			flush()
			inHunk = true
			currentHeader = strings.TrimSuffix(line, "\n")
			current.WriteString(line)
			continue
		}
		if !inHunk {
			header.WriteString(line)
			continue
		}
		current.WriteString(line)
	}
	flush()
	return hunks
}

// ApplyCached applies a patch to the index only. The working tree is untouched,
// which is what makes per-hunk staging safe.
func (c *Client) ApplyCached(ctx context.Context, patch string, reverse bool) error {
	if strings.TrimSpace(patch) == "" {
		return fmt.Errorf("%w: empty patch", ErrForbidden)
	}
	if !strings.HasSuffix(patch, "\n") {
		patch += "\n"
	}
	args := []string{"apply", "--cached"}
	if reverse {
		args = append(args, "--reverse")
	}
	args = append(args, "--whitespace=nowarn", "-")
	_, _, err := c.runInput(ctx, patch, args...)
	if err != nil {
		return fmt.Errorf("apply cached patch: %w", err)
	}
	return nil
}

// RestoreStaged unstages paths without touching the working tree.
func (c *Client) RestoreStaged(ctx context.Context, paths []string) error {
	clean, err := checkPaths(paths)
	if err != nil {
		return err
	}
	if len(clean) == 0 {
		clean = []string{"."}
	}
	args := append([]string{"restore", "--staged", "--"}, clean...)
	_, _, err = c.run(ctx, args...)
	if err != nil {
		return fmt.Errorf("restore staged: %w", err)
	}
	return nil
}

// DiffRange returns the diff for a range such as main..HEAD.
func (c *Client) DiffRange(ctx context.Context, rangeSpec string) (string, error) {
	if err := checkRange(rangeSpec); err != nil {
		return "", err
	}
	out, _, err := c.run(ctx, "diff", rangeSpec, "--")
	if err != nil {
		return "", fmt.Errorf("diff %s: %w", rangeSpec, err)
	}
	return out, nil
}
