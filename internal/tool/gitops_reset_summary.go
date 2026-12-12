// gitops_reset_summary.go holds the reset sentences and mode validation.
package tool

import (
	"fmt"
	"strings"
)

func commitWord(n int) string {
	if n == 1 {
		return "1 commit"
	}
	return fmt.Sprintf("%d commits", n)
}

// summary is the human sentence shown on the permission card and in output.
func (p resetPlan) summary() string {
	if len(p.paths) > 0 {
		return fmt.Sprintf("paths: unstage %s, working tree stays as it is", pathsSummary(p.paths))
	}
	n := len(p.commits)
	switch p.mode {
	case "soft":
		return fmt.Sprintf("soft: uncommit %s, changes stay staged", commitWord(n))
	case "hard":
		if n == 0 {
			return "hard: discard all uncommitted changes"
		}
		return fmt.Sprintf("hard: discard %s AND all uncommitted changes", commitWord(n))
	case "keep":
		return fmt.Sprintf("keep: move to %s, keep local changes when safe", p.target)
	default:
		return fmt.Sprintf("mixed: uncommit %s, changes stay in your files (unstaged)", commitWord(n))
	}
}

func pathsSummary(paths []string) string {
	const shown = 4
	if len(paths) <= shown {
		return strings.Join(paths, ", ")
	}
	return strings.Join(paths[:shown], ", ") + fmt.Sprintf(" +%d more", len(paths)-shown)
}

// resetMode normalises and validates the requested mode.
func resetMode(raw string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(raw))
	if mode == "" {
		return "mixed", nil
	}
	switch mode {
	case "soft", "mixed", "hard", "keep":
		return mode, nil
	}
	return "", fmt.Errorf("mode must be soft, mixed, hard, or keep")
}
