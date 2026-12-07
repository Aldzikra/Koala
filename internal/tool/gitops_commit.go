// gitops_commit.go plans commit groups and validates semantic commits.
package tool

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/aldzikra/koala/pkg/git"
)

type commitGroup struct {
	category string
	scope    string
	files    []string
}

func scopeForPath(p string) string {
	dir := path.Dir(p)
	if dir == "." || dir == "" {
		return "repository"
	}
	return strings.Split(dir, "/")[0]
}

func (t *GitOpsTool) splitCommits(ctx context.Context, _ gitOpsArgs) (Result, error) {
	stats, staged, err := t.splitStats(ctx)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if len(stats) == 0 {
		return Result{Content: "no changes to split"}, nil
	}

	diff, err := t.gitClient.Diff(ctx, staged)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	hasFix := categoryFixPattern.MatchString(diff)
	return truncated(renderCommitPlan(staged, groupCommits(stats), hasFix)), nil
}

// splitStats prefers staged changes and falls back to the working tree.
func (t *GitOpsTool) splitStats(ctx context.Context) ([]git.FileStat, bool, error) {
	stats, err := t.gitClient.DiffNumstat(ctx, true)
	if err != nil {
		return nil, false, err
	}
	if len(stats) > 0 {
		return stats, true, nil
	}
	stats, err = t.gitClient.DiffNumstat(ctx, false)
	if err != nil {
		return nil, false, err
	}
	return stats, false, nil
}

func groupCommits(stats []git.FileStat) map[string]*commitGroup {
	groups := make(map[string]*commitGroup)
	for _, stat := range stats {
		category := categoryForPath(stat.Path)
		scope := scopeForPath(stat.Path)
		if category == "migration" {
			scope = "db"
		}
		key := category + "\x00" + scope
		group, ok := groups[key]
		if !ok {
			group = &commitGroup{category: category, scope: scope}
			groups[key] = group
		}
		group.files = append(group.files, stat.Path)
	}
	return groups
}

func renderCommitPlan(staged bool, groups map[string]*commitGroup, hasFix bool) string {
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var sb strings.Builder
	if staged {
		sb.WriteString("Staged changes grouped into commits:\n\n")
	} else {
		sb.WriteString("Working tree changes grouped into commits (stage each group first):\n\n")
	}
	for i, key := range keys {
		group := groups[key]
		commitType, summary := commitTypeAndSummary(group.category, group.scope, hasFix)
		header := commitType
		if group.scope != "" {
			header += "(" + group.scope + ")"
		}
		_, _ = fmt.Fprintf(&sb, "%d. %s: %s\n", i+1, header, summary)
		sort.Strings(group.files)
		for _, file := range group.files {
			_, _ = fmt.Fprintf(&sb, "   - %s\n", file)
		}
	}
	return sb.String()
}

func commitTypeAndSummary(category, scope string, hasFix bool) (string, string) {
	switch category {
	case "test":
		return "test", "add " + scope + " tests"
	case "docs":
		return "docs", "update " + scope + " docs"
	case "config", "deps":
		return "chore", "update " + scope + " configuration"
	case "migration":
		return "feat", "add database migration"
	default:
		if hasFix {
			return "fix", "fix " + scope + " issues"
		}
		return "feat", "update " + scope + " changes"
	}
}

var (
	categoryFixPattern   = regexp.MustCompile(`(?i)\b(fix|bug)\b`)
	commitMessagePattern = regexp.MustCompile(`^(feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert)(\([a-z0-9._/-]+\))?!?: .{1,72}$`)
)

func (t *GitOpsTool) semanticCommit(ctx context.Context, in gitOpsArgs) (Result, error) {
	message := strings.TrimSpace(in.Message)
	if message == "" {
		return Result{Error: "message is required for semantic_commit"}, nil
	}
	firstLine := strings.SplitN(message, "\n", 2)[0]
	if !commitMessagePattern.MatchString(firstLine) {
		return Result{Error: "message must be a conventional commit: type(scope): subject (subject at most 72 characters)"}, nil
	}

	stats, err := t.gitClient.DiffNumstat(ctx, true)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if len(stats) == 0 {
		return Result{Error: "nothing staged"}, nil
	}
	var secretFiles []string
	for _, stat := range stats {
		if stat.Binary || stat.Status == "D" {
			continue
		}
		diff, diffErr := t.gitClient.DiffFile(ctx, stat.Path, true)
		if diffErr != nil {
			return Result{Error: diffErr.Error()}, nil
		}
		if git.ContainsSecret(git.DiffAddedText(diff)) {
			secretFiles = append(secretFiles, stat.Path)
		}
	}
	if len(secretFiles) > 0 {
		sort.Strings(secretFiles)
		return Result{Error: "refusing to commit: staged lines look like secrets in " + strings.Join(secretFiles, ", ")}, nil
	}

	if err := t.gitClient.Commit(ctx, git.CommitOptions{Message: message}); err != nil {
		return Result{Error: err.Error()}, nil
	}
	logs, err := t.gitClient.Log(ctx, 1)
	if err != nil || len(logs) == 0 {
		return Result{Content: "committed: " + firstLine}, nil
	}
	hash := logs[0].Hash
	if len(hash) > 7 {
		hash = hash[:7]
	}
	return Result{Content: fmt.Sprintf("committed %s: %s", hash, logs[0].Message)}, nil
}
