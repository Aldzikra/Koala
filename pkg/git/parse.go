// parse.go holds the small line-oriented helpers shared by the git output
// parsers.
package git

import "strings"

// splitLines splits command output on newlines, dropping only the trailing
// newline so leading whitespace and interior blank lines stay intact.
func splitLines(out string) []string {
	return strings.Split(strings.TrimRight(out, "\n"), "\n")
}

// nonEmptyLines splits output on newlines and drops blank lines, preserving
// each remaining line verbatim.
func nonEmptyLines(out string) []string {
	raw := splitLines(out)
	lines := make([]string, 0, len(raw))
	for _, line := range raw {
		if strings.TrimSpace(line) == "" {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}

// applyNumstat copies per-file counts onto stats, falling back to a rename's
// old path when the new path is not present in the numstat output.
func applyNumstat(stats []FileStat, counts map[string]numstatCount) {
	for i := range stats {
		count, ok := counts[stats[i].Path]
		if !ok && stats[i].OldPath != "" {
			count, ok = counts[stats[i].OldPath]
		}
		if !ok {
			continue
		}
		stats[i].Added = count.Added
		stats[i].Deleted = count.Deleted
		stats[i].Binary = count.Binary
	}
}
