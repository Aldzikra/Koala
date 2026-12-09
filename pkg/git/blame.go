// blame.go annotates line ranges with git blame.
package git

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var blameHeader = regexp.MustCompile(`^([0-9a-fA-F]{40}) \d+ (\d+)`)

// Blame annotates a line range with git blame.
func (c *Client) Blame(ctx context.Context, path string, start, end int) ([]BlameLine, error) {
	p, err := checkPath(path)
	if err != nil {
		return nil, err
	}
	if start <= 0 {
		start = 1
	}
	if end <= 0 {
		end = start
	}
	if end < start {
		return nil, fmt.Errorf("%w: invalid blame range %d,%d", ErrForbidden, start, end)
	}
	out, _, err := c.run(ctx, "blame", "--line-porcelain",
		"-L", fmt.Sprintf("%d,%d", start, end), "--", p)
	if err != nil {
		return nil, fmt.Errorf("blame %s: %w", p, err)
	}
	return parseBlame(out), nil
}

func parseBlame(out string) []BlameLine {
	var lines []BlameLine
	var current *BlameLine
	for _, line := range splitLines(out) {
		if m := blameHeader.FindStringSubmatch(line); m != nil {
			if current != nil {
				lines = append(lines, *current)
			}
			number, _ := strconv.Atoi(m[2])
			current = &BlameLine{Commit: m[1], Line: number}
			continue
		}
		if current == nil {
			continue
		}
		switch {
		case strings.HasPrefix(line, "author "):
			current.Author = strings.TrimPrefix(line, "author ")
		case strings.HasPrefix(line, "author-time "):
			if unix, convErr := strconv.ParseInt(strings.TrimPrefix(line, "author-time "), 10, 64); convErr == nil {
				current.Date = time.Unix(unix, 0).UTC().Format(time.RFC3339)
			}
		case strings.HasPrefix(line, "summary "):
			current.Summary = strings.TrimPrefix(line, "summary ")
		case strings.HasPrefix(line, "\t"):
			current.Text = strings.TrimPrefix(line, "\t")
			lines = append(lines, *current)
			current = nil
		}
	}
	if current != nil {
		lines = append(lines, *current)
	}
	return lines
}
