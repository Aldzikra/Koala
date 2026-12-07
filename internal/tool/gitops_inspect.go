// gitops_inspect.go reports conflicts, pull-request summaries, blame, and
// backups.
package tool

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/aldzikra/koala/pkg/git"
)

const maxConflictLines = 60

func (t *GitOpsTool) conflicts(ctx context.Context, in gitOpsArgs) (Result, error) {
	if strings.TrimSpace(in.Path) == "" {
		files, err := t.gitClient.ConflictFiles(ctx)
		if err != nil {
			return Result{Error: err.Error()}, nil
		}
		if len(files) == 0 {
			return Result{Content: "no conflicts"}, nil
		}
		var sb strings.Builder
		for _, file := range files {
			blocks, blockErr := t.gitClient.ConflictBlocks(ctx, file)
			if blockErr != nil {
				_, _ = fmt.Fprintf(&sb, "%s (blocks: unknown)\n", file)
				continue
			}
			_, _ = fmt.Fprintf(&sb, "%s (%d conflict block(s))\n", file, blocks)
		}
		return truncated(sb.String()), nil
	}

	base, ours, theirs, err := t.gitClient.ConflictStages(ctx, in.Path)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if base == "" && ours == "" && theirs == "" {
		return Result{Content: "no conflict stages for " + in.Path}, nil
	}
	var sb strings.Builder
	for _, section := range []struct {
		name string
		body string
	}{
		{"OURS", ours},
		{"BASE", base},
		{"THEIRS", theirs},
	} {
		_, _ = fmt.Fprintf(&sb, "=== %s ===\n", section.name)
		if section.body == "" {
			sb.WriteString("(missing stage)\n")
			continue
		}
		sb.WriteString(limitLines(section.body, maxConflictLines))
	}
	sb.WriteString("\nPropose a resolution to the developer; do not write the file before they agree.\n")
	return truncated(sb.String()), nil
}

func (t *GitOpsTool) baseRef(ctx context.Context, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested != "" {
		return requested, nil
	}
	var candidates []string
	if current, err := t.gitClient.CurrentBranch(ctx); err == nil && current != "" {
		if upstream, upstreamErr := t.gitClient.Upstream(ctx); upstreamErr == nil && upstream != "" {
			candidates = append(candidates, upstream)
		}
	}
	candidates = append(candidates, "main", "master")
	for _, candidate := range candidates {
		if _, err := t.gitClient.MergeBase(ctx, candidate, "HEAD"); err == nil {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("cannot resolve a base branch; pass base explicitly")
}

func (t *GitOpsTool) prSummary(ctx context.Context, in gitOpsArgs) (Result, error) {
	base, logs, stats, diff, err := t.prInputs(ctx, in.Base)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return truncated(renderPRSummary(base, logs, stats, diff)), nil
}

// prInputs collects the base, commits, stats, and diff a PR summary needs.
func (t *GitOpsTool) prInputs(ctx context.Context, requestedBase string) (string, []git.LogEntry, []git.FileStat, string, error) {
	base, err := t.baseRef(ctx, requestedBase)
	if err != nil {
		return "", nil, nil, "", err
	}
	mergeBase, err := t.gitClient.MergeBase(ctx, base, "HEAD")
	if err != nil {
		return "", nil, nil, "", err
	}
	rangeSpec := mergeBase + "..HEAD"
	logs, err := t.gitClient.LogRange(ctx, rangeSpec, 50)
	if err != nil {
		return "", nil, nil, "", err
	}
	stats, err := t.gitClient.DiffRangeNumstat(ctx, rangeSpec)
	if err != nil {
		return "", nil, nil, "", err
	}
	diff, err := t.gitClient.DiffRange(ctx, rangeSpec)
	if err != nil {
		return "", nil, nil, "", err
	}
	return base, logs, stats, diff, nil
}

func renderPRSummary(base string, logs []git.LogEntry, stats []git.FileStat, diff string) string {
	var sb strings.Builder
	writePRTitle(&sb, logs)
	writePRCommits(&sb, base, logs)
	writePRChanges(&sb, stats)
	writePRRisks(&sb, stats, diff)
	writePRTesting(&sb, stats)
	return sb.String()
}

func writePRTitle(sb *strings.Builder, logs []git.LogEntry) {
	title := "chore: update project"
	if len(logs) > 0 {
		title = logs[0].Message
	}
	sb.WriteString("## Title (suggested)\n\n")
	sb.WriteString(title + "\n\n")
}

func writePRCommits(sb *strings.Builder, base string, logs []git.LogEntry) {
	sb.WriteString("## Summary\n\n")
	if len(logs) == 0 {
		sb.WriteString("- no commits ahead of " + base + "\n")
		return
	}
	for _, entry := range logs {
		_, _ = fmt.Fprintf(sb, "- %s %s\n", shortHash(entry.Hash), entry.Message)
	}
}

func writePRChanges(sb *strings.Builder, stats []git.FileStat) {
	sb.WriteString("\n## Changes\n\n")
	if len(stats) == 0 {
		sb.WriteString("No file changes.\n")
		return
	}
	sb.WriteString("| File | Category | +/- |\n| --- | --- | --- |\n")
	for _, stat := range stats {
		_, _ = fmt.Fprintf(sb, "| %s | %s | %s |\n", stat.Path, categoryForPath(stat.Path), statCounts(stat))
	}
}

func writePRRisks(sb *strings.Builder, stats []git.FileStat, diff string) {
	sb.WriteString("\n## Risks\n\n")
	risks := prRisks(stats, diff)
	if len(risks) == 0 {
		sb.WriteString("- none detected\n")
		return
	}
	for _, risk := range risks {
		sb.WriteString("- " + risk + "\n")
	}
}

func writePRTesting(sb *strings.Builder, stats []git.FileStat) {
	sb.WriteString("\n## Testing\n\n")
	var tests []string
	for _, stat := range stats {
		if categoryForPath(stat.Path) == "test" {
			tests = append(tests, stat.Path)
		}
	}
	if len(tests) == 0 {
		sb.WriteString("no test changes\n")
		return
	}
	sort.Strings(tests)
	for _, file := range tests {
		sb.WriteString("- " + file + "\n")
	}
}

func prRisks(stats []git.FileStat, diff string) []string {
	seen := make(map[string]bool)
	var risks []string
	add := func(risk string) {
		if seen[risk] {
			return
		}
		seen[risk] = true
		risks = append(risks, risk)
	}
	for _, stat := range stats {
		category := categoryForPath(stat.Path)
		if category == "migration" {
			add("RISK:migration — " + stat.Path)
		}
		if category == "deps" {
			add("RISK:deps — " + stat.Path)
		}
		if stat.Added+stat.Deleted > largeChangeThreshold {
			add(fmt.Sprintf("RISK:large — %s (+%d -%d)", stat.Path, stat.Added, stat.Deleted))
		}
	}
	if git.ContainsSecret(git.DiffAddedText(diff)) {
		add("SECRET? — changed lines match a credential pattern; review them before opening the PR")
	}
	return risks
}

const maxBlameLines = 200

func (t *GitOpsTool) blameContext(ctx context.Context, in gitOpsArgs) (Result, error) {
	if strings.TrimSpace(in.Path) == "" {
		return Result{Error: "path is required for blame_context"}, nil
	}
	start, end := in.StartLine, in.EndLine
	if start <= 0 {
		start = 1
	}
	if end <= 0 {
		end = start + 99
	}
	if end < start {
		return Result{Error: fmt.Sprintf("invalid line range %d,%d", start, end)}, nil
	}
	if end-start+1 > maxBlameLines {
		end = start + maxBlameLines - 1
	}
	lines, err := t.gitClient.Blame(ctx, in.Path, start, end)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	var sb strings.Builder
	for _, line := range lines {
		date := line.Date
		if parsed, parseErr := time.Parse(time.RFC3339, line.Date); parseErr == nil {
			date = parsed.Format("2006-01-02")
		}
		_, _ = fmt.Fprintf(&sb, "%d | %s | %s | %s | %s | %s\n",
			line.Line, shortHash(line.Commit), line.Author, date, line.Summary, line.Text)
	}
	return truncated(sb.String()), nil
}

func (t *GitOpsTool) backups(ctx context.Context, _ gitOpsArgs) (Result, error) {
	backups, err := t.gitClient.ListBackups(ctx)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if len(backups) == 0 {
		return Result{Content: "no backups"}, nil
	}
	var sb strings.Builder
	for _, backup := range backups {
		_, _ = fmt.Fprintf(&sb, "%s  %s  %s\n", backup.Ref, backup.Hash, backup.Date)
		_, _ = fmt.Fprintf(&sb, "  restore files:  git stash apply %s\n", backup.Hash)
		_, _ = fmt.Fprintf(&sb, "  restore branch: git switch -c restore-%s %s\n", backup.Hash, backup.Hash)
	}
	return truncated(sb.String()), nil
}
