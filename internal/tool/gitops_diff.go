// gitops_diff.go inspects diffs, lists hunks, and stages or unstages them.
package tool

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/aldzikra/koala/pkg/git"
)

func (t *GitOpsTool) analyzeDiff(ctx context.Context, in gitOpsArgs) (Result, error) {
	stats, err := t.gitClient.DiffNumstat(ctx, in.Staged)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if len(stats) == 0 {
		return Result{Content: "no changes"}, nil
	}

	var sb strings.Builder
	totalAdded, totalDeleted := 0, 0
	categoryLines := make(map[string]int)
	categoryFiles := make(map[string]int)
	for _, stat := range stats {
		category := categoryForPath(stat.Path)
		categoryLines[category] += stat.Added + stat.Deleted
		categoryFiles[category]++
		totalAdded += stat.Added
		totalDeleted += stat.Deleted

		flags := statFlags(ctx, t.gitClient, stat, in.Staged)
		line := fmt.Sprintf("%s  %s  %s  [%s]", stat.Status, statCounts(stat), statPath(stat), category)
		if len(flags) > 0 {
			line += " [" + strings.Join(flags, ", ") + "]"
		}
		sb.WriteString(line + "\n")
	}

	dominant := ""
	var dominantLines, dominantFiles int
	for category, lines := range categoryLines {
		files := categoryFiles[category]
		if dominant == "" || lines > dominantLines ||
			(lines == dominantLines && files > dominantFiles) ||
			(lines == dominantLines && files == dominantFiles && category < dominant) {
			dominant, dominantLines, dominantFiles = category, lines, files
		}
	}
	_, _ = fmt.Fprintf(&sb, "%d file(s) · +%d -%d · dominant category: %s\n",
		len(stats), totalAdded, totalDeleted, dominant)
	return truncated(sb.String()), nil
}

func (t *GitOpsTool) hunks(ctx context.Context, in gitOpsArgs) (Result, error) {
	if strings.TrimSpace(in.Path) == "" {
		return Result{Error: "path is required for hunks"}, nil
	}
	hunks, err := t.gitClient.Hunks(ctx, in.Path, in.Staged)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if len(hunks) == 0 {
		return Result{Content: "no hunks"}, nil
	}

	const maxHunkLines = 40
	var sb strings.Builder
	for i, hunk := range hunks {
		if i > 0 {
			sb.WriteString("\n")
		}
		lines := strings.Split(strings.TrimSuffix(hunk.Patch, "\n"), "\n")
		_, _ = fmt.Fprintf(&sb, "#%d %s\n", hunk.Index, hunk.Header)
		if len(lines) > maxHunkLines {
			_, _ = fmt.Fprintf(&sb, "%s\n… +%d lines\n", strings.Join(lines[:maxHunkLines], "\n"), len(lines)-maxHunkLines)
			continue
		}
		sb.WriteString(strings.Join(lines, "\n") + "\n")
	}
	return truncated(git.MaskSecrets(sb.String())), nil
}

func orderedHunkIndexes(hunks []git.Hunk, indexes []int) ([]int, error) {
	if len(indexes) == 0 {
		return nil, fmt.Errorf("hunk_indexes is empty")
	}
	seen := make(map[int]bool, len(indexes))
	ordered := make([]int, 0, len(indexes))
	for _, idx := range indexes {
		if idx < 0 || idx >= len(hunks) {
			return nil, fmt.Errorf("hunk index %d is out of range (%d hunk(s))", idx, len(hunks))
		}
		if seen[idx] {
			continue
		}
		seen[idx] = true
		ordered = append(ordered, idx)
	}
	// Apply from the largest index down so earlier line numbers stay valid.
	sort.Sort(sort.Reverse(sort.IntSlice(ordered)))
	return ordered, nil
}

func indexList(indexes []int) string {
	parts := make([]string, len(indexes))
	for i, idx := range indexes {
		parts[i] = fmt.Sprintf("#%d", idx)
	}
	return strings.Join(parts, ", ")
}

func (t *GitOpsTool) stageHunks(ctx context.Context, in gitOpsArgs) (Result, error) {
	if len(in.HunkIndexes) > 0 {
		return t.stageSelectedHunks(ctx, in)
	}

	paths := cleanPaths(in.Paths)
	if len(paths) == 0 && strings.TrimSpace(in.Path) != "" {
		paths = []string{strings.TrimSpace(in.Path)}
	}
	if len(paths) == 0 {
		return Result{Error: "path or paths is required to stage a whole file"}, nil
	}
	if err := t.gitClient.Add(ctx, paths); err != nil {
		return Result{Error: err.Error()}, nil
	}
	staged, err := t.gitClient.DiffNumstat(ctx, true)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	content := "staged: " + strings.Join(paths, ", ") + "\n" + statsTable(staged)
	return truncated(content), nil
}

func (t *GitOpsTool) stageSelectedHunks(ctx context.Context, in gitOpsArgs) (Result, error) {
	p := strings.TrimSpace(in.Path)
	if p == "" {
		return Result{Error: "path is required when hunk_indexes are given"}, nil
	}
	hunks, err := t.gitClient.Hunks(ctx, p, false)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	indexes, err := orderedHunkIndexes(hunks, in.HunkIndexes)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if err := t.applyStagedHunks(ctx, hunks, indexes); err != nil {
		return Result{Error: err.Error()}, nil
	}
	staged, err := t.gitClient.DiffNumstat(ctx, true)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	content := fmt.Sprintf("staged hunk(s) %s from %s\n%s", indexList(indexes), p, statsTable(staged))
	return truncated(content), nil
}

func (t *GitOpsTool) applyStagedHunks(ctx context.Context, hunks []git.Hunk, indexes []int) error {
	for _, idx := range indexes {
		if err := t.gitClient.ApplyCached(ctx, hunks[idx].Patch, false); err != nil {
			return fmt.Errorf("stage hunk #%d: %w", idx, err)
		}
	}
	return nil
}

func (t *GitOpsTool) unstage(ctx context.Context, in gitOpsArgs) (Result, error) {
	if len(in.HunkIndexes) > 0 {
		p := strings.TrimSpace(in.Path)
		if p == "" {
			return Result{Error: "path is required when hunk_indexes are given"}, nil
		}
		hunks, err := t.gitClient.Hunks(ctx, p, true)
		if err != nil {
			return Result{Error: err.Error()}, nil
		}
		indexes, err := orderedHunkIndexes(hunks, in.HunkIndexes)
		if err != nil {
			return Result{Error: err.Error()}, nil
		}
		for _, idx := range indexes {
			if err := t.gitClient.ApplyCached(ctx, hunks[idx].Patch, true); err != nil {
				return Result{Error: fmt.Sprintf("unstage hunk #%d: %v", idx, err)}, nil
			}
		}
		return Result{Content: fmt.Sprintf("unstaged hunk(s) %s from %s", indexList(indexes), p)}, nil
	}

	paths := cleanPaths(in.Paths)
	if len(paths) == 0 && strings.TrimSpace(in.Path) != "" {
		paths = []string{strings.TrimSpace(in.Path)}
	}
	if len(paths) == 0 {
		return Result{Error: "path or paths is required to unstage"}, nil
	}
	if err := t.gitClient.RestoreStaged(ctx, paths); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: "unstaged: " + strings.Join(paths, ", ")}, nil
}

func cleanPaths(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}
