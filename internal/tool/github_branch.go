// github_branch.go suggests a deterministic feature branch when a pull
// request would start from a protected branch or from its own base.
package tool

import (
	"context"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/pkg/git"
)

// headBlockedError carries why pr_create refused the current head.
type headBlockedError struct {
	head      string
	base      string
	protected bool
}

func (e *headBlockedError) Error() string {
	if e.protected {
		return fmt.Sprintf("branch %q is protected; push a feature branch instead", e.head)
	}
	return fmt.Sprintf("head and base are both %q; switch to a feature branch first", e.head)
}

// branchSuggestion explains the blocked pull request and proposes a branch
// name plus the exact steps, without running any of them.
func (t *GitHubOpsTool) branchSuggestion(ctx context.Context, blocked *headBlockedError) string {
	base := blocked.base
	if base == "" {
		base = "main"
	}
	ref := base
	if _, err := t.gitClient.ResolveRef(ctx, "origin/"+base); err == nil {
		ref = "origin/" + base
	}
	rangeSpec := ref + "..HEAD"
	logs, _ := t.gitClient.LogRange(ctx, rangeSpec, 50)
	stats, _ := t.gitClient.DiffRangeNumstat(ctx, rangeSpec)
	snapshot, _ := t.gitClient.StatusSnapshot(ctx)

	name := suggestedBranchName(logs, stats)
	var out strings.Builder
	switch {
	case blocked.head == base && blocked.protected:
		fmt.Fprintf(&out, "cannot open a pull request: head and base are both %q and the branch is protected.\n", blocked.head)
	case blocked.protected:
		fmt.Fprintf(&out, "cannot open a pull request: branch %q is protected.\n", blocked.head)
	default:
		fmt.Fprintf(&out, "cannot open a pull request: head and base are both %q.\n", blocked.head)
	}
	fmt.Fprintf(&out, "suggested branch: %s\n", name)
	fmt.Fprintf(&out, "type: %s (dominant conventional commit)\n", strings.SplitN(name, "/", 2)[0])

	writeBranchCommitStatus(&out, logs)
	writeBranchWorkStatus(&out, snapshot)
	writeBranchFiles(&out, stats)
	writeBranchSteps(&out, name, base)
	return out.String()
}

func writeBranchCommitStatus(out *strings.Builder, logs []git.LogEntry) {
	fmt.Fprintf(out, "\nlocal commits not pushed to base (%d):\n", len(logs))
	if len(logs) == 0 {
		out.WriteString("  none\n")
		return
	}
	for i, entry := range logs {
		if i == 5 {
			fmt.Fprintf(out, "  … +%d more\n", len(logs)-i)
			break
		}
		fmt.Fprintf(out, "  %s %s\n", shortHash(entry.Hash), entry.Message)
	}
}

func writeBranchWorkStatus(out *strings.Builder, snapshot git.StatusSnapshot) {
	untracked, modified := 0, 0
	for _, file := range snapshot.Files {
		if file.Index == "?" {
			untracked++
			continue
		}
		if file.Work != "." && file.Work != "" {
			modified++
		}
	}
	fmt.Fprintf(out, "uncommitted changes: %d staged · %d modified · %d deleted · %d untracked\n",
		snapshot.Staged, modified, snapshot.Deleted, untracked)
	if snapshot.Staged+modified+snapshot.Deleted+untracked > 0 {
		out.WriteString("  commit these on the new branch before opening the pull request\n")
	}
}

func writeBranchFiles(out *strings.Builder, stats []git.FileStat) {
	if len(stats) == 0 {
		return
	}
	out.WriteString("changed files: ")
	for i, stat := range stats {
		if i == 4 {
			fmt.Fprintf(out, "… +%d", len(stats)-i)
			break
		}
		if i > 0 {
			out.WriteString(", ")
		}
		out.WriteString(stat.Path)
	}
	out.WriteString("\n")
}

func writeBranchSteps(out *strings.Builder, name, base string) {
	out.WriteString("\nsteps (run only after the developer agrees with this branch name):\n")
	fmt.Fprintf(out, "  1. create and switch: git_ops {action: \"branch\", sub: \"create\", name: %q}\n", name)
	out.WriteString("  2. commit uncommitted changes with git_ops semantic_commit, if any\n")
	out.WriteString("  3. move unpushed local commits onto the new branch without changing remote main; a local reset of main is destructive and needs git.allow_destructive plus explicit permission\n")
	fmt.Fprintf(out, "  4. push the branch, then github_ops {action: \"pr_create\", head: %q, base: %q}\n", name, base)
}

// suggestedBranchName builds <type>/<slug> from the commits or the diff.
func suggestedBranchName(logs []git.LogEntry, stats []git.FileStat) string {
	changeType := dominantChangeType(logs, stats)
	return changeType + "/" + branchSlug(logs, stats)
}

func dominantChangeType(logs []git.LogEntry, stats []git.FileStat) string {
	counts := map[string]int{}
	for _, entry := range logs {
		if kind := conventionalType(entry.Message); kind != "" {
			counts[kind]++
		}
	}
	best, bestCount := "", 0
	for _, kind := range []string{"feat", "fix", "docs", "refactor", "chore"} {
		if counts[kind] > bestCount {
			best, bestCount = kind, counts[kind]
		}
	}
	if best != "" {
		return best
	}
	return inferChangeType(stats)
}

func conventionalType(message string) string {
	lower := strings.ToLower(strings.TrimSpace(message))
	index := strings.IndexByte(lower, ':')
	if index <= 0 {
		return ""
	}
	prefix := strings.TrimSpace(lower[:index])
	if head, _, ok := strings.Cut(prefix, "("); ok {
		prefix = head
	}
	switch prefix {
	case "feat", "fix", "docs", "chore", "refactor":
		return prefix
	}
	return ""
}

// inferChangeType falls back to the touched paths when no commit follows the
// conventional format.
func inferChangeType(stats []git.FileStat) string {
	if len(stats) == 0 {
		return "chore"
	}
	docs := 0
	for _, stat := range stats {
		if isDocsPath(stat.Path) {
			docs++
		}
	}
	if docs == len(stats) {
		return "docs"
	}
	return "chore"
}

func branchSlug(logs []git.LogEntry, stats []git.FileStat) string {
	var candidates []string
	if len(logs) > 0 {
		candidates = append(candidates, stripConventional(logs[0].Message))
	}
	for _, stat := range stats {
		candidates = append(candidates, pathWords(stat.Path))
	}
	candidates = append(candidates, "update project files")
	for _, candidate := range candidates {
		if slug := slugFromWords(slugWords(candidate)); slug != "" {
			return slug
		}
	}
	return "update-project-files"
}

func stripConventional(message string) string {
	if conventionalType(message) == "" {
		return strings.TrimSpace(message)
	}
	if index := strings.IndexByte(message, ':'); index >= 0 {
		return strings.TrimSpace(message[index+1:])
	}
	return strings.TrimSpace(message)
}

func pathWords(path string) string {
	path = strings.ReplaceAll(path, "\\", "/")
	parts := strings.Split(path, "/")
	base := parts[len(parts)-1]
	if dot := strings.LastIndexByte(base, '.'); dot > 0 {
		base = base[:dot]
	}
	if len(parts) > 1 {
		return parts[len(parts)-2] + " " + base
	}
	return base
}

var slugFillers = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true, "of": true,
	"to": true, "for": true, "in": true, "on": true, "with": true, "from": true,
	"by": true, "this": true, "that": true, "into": true,
}

func isSlugChar(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
}

func slugWords(text string) []string {
	var words []string
	split := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !isSlugChar(r)
	})
	for _, word := range split {
		if word == "" || slugFillers[word] {
			continue
		}
		words = append(words, word)
		if len(words) == 5 {
			break
		}
	}
	return words
}

// slugFromWords keeps 3 to 5 words within 40 characters, padding short titles
// with deterministic context words.
func slugFromWords(words []string) string {
	if len(words) == 0 {
		return ""
	}
	kept, length := []string{}, 0
	for _, word := range words {
		if len(kept) == 5 {
			break
		}
		extra := len(word)
		if len(kept) > 0 {
			extra++
		}
		if length+extra > 40 {
			break
		}
		kept = append(kept, word)
		length += extra
	}
	for _, filler := range []string{"update", "project", "changes"} {
		if len(kept) >= 3 {
			break
		}
		extra := len(filler)
		if len(kept) > 0 {
			extra++
		}
		if length+extra > 40 || containsWord(kept, filler) {
			continue
		}
		kept = append(kept, filler)
		length += extra
	}
	return strings.Join(kept, "-")
}

func containsWord(words []string, target string) bool {
	for _, word := range words {
		if word == target {
			return true
		}
	}
	return false
}
