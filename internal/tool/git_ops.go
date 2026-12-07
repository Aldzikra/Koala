package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/git"
)

// GitOpsPolicy narrows what the advanced git tool may change. The zero value
// keeps destructive actions disabled and protects main and master.
type GitOpsPolicy struct {
	AllowDestructive  bool
	ProtectedBranches []string
}

// DefaultGitOpsPolicy is used when no configuration is supplied.
func DefaultGitOpsPolicy() GitOpsPolicy {
	return GitOpsPolicy{ProtectedBranches: []string{"main", "master"}}
}

func (p GitOpsPolicy) protected(branch string) bool {
	for _, name := range p.ProtectedBranches {
		if strings.TrimSpace(name) == branch {
			return true
		}
	}
	return false
}

// GitOpsTool exposes higher-level git workflows: per-hunk staging, conflict
// inspection, branch and stash management, blame context and backups.
type GitOpsTool struct {
	gitClient *git.Client
	policy    GitOpsPolicy
}

// NewGitOps creates the advanced git tool.
func NewGitOps(gitClient *git.Client, policy GitOpsPolicy) *GitOpsTool {
	if policy.ProtectedBranches == nil {
		policy.ProtectedBranches = DefaultGitOpsPolicy().ProtectedBranches
	}
	return &GitOpsTool{gitClient: gitClient, policy: policy}
}

func (t *GitOpsTool) Name() string { return "git_ops" }
func (t *GitOpsTool) Description() string {
	return "Advanced git workflows: inspect diffs and hunks, stage per hunk, manage branches and stashes, resolve conflicts, summarize pull requests, read blame and list backups"
}

// RequiresConfirmation is true so plan mode and the HTTP API treat this tool as
// a writer. Actual prompts use NeedsConfirmation, which allows read-only
// actions without approval.
func (t *GitOpsTool) RequiresConfirmation() bool { return true }

func (t *GitOpsTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type: gemini.SchemaObject,
		Properties: map[string]*gemini.Schema{
			"action": {
				Type: gemini.SchemaString,
				Enum: []string{
					"analyze_diff", "hunks", "stage_hunks", "unstage", "split_commits",
					"semantic_commit", "branch", "stash", "conflicts", "pr_summary",
					"blame_context", "backups",
				},
				Description: "The advanced git workflow to run",
			},
			"staged":       {Type: gemini.SchemaBoolean, Description: "Use the index instead of the working tree (analyze_diff, hunks)"},
			"path":         {Type: gemini.SchemaString, Description: "Repository-relative file path (hunks, conflicts, blame_context, stage_hunks, unstage)"},
			"hunk_indexes": {Type: gemini.SchemaArray, Items: &gemini.Schema{Type: gemini.SchemaInteger}, Description: "Zero-based hunk indexes to stage or unstage; empty means the whole file"},
			"paths":        {Type: gemini.SchemaArray, Items: &gemini.Schema{Type: gemini.SchemaString}, Description: "Repository-relative paths to stage or unstage entirely"},
			"message":      {Type: gemini.SchemaString, Description: "Commit message (semantic_commit)"},
			"sub": {
				Type:        gemini.SchemaString,
				Enum:        []string{"list", "create", "switch", "rename", "delete", "show", "push", "apply", "pop", "drop"},
				Description: "Sub-action for branch and stash",
			},
			"name":       {Type: gemini.SchemaString, Description: "Branch name, or stash message when pushing a stash"},
			"new_name":   {Type: gemini.SchemaString, Description: "New branch name (branch rename)"},
			"ref":        {Type: gemini.SchemaString, Description: "Stash reference, for example stash@{0}"},
			"base":       {Type: gemini.SchemaString, Description: "Base branch or ref for pr_summary; defaults to the upstream branch, then main, then master"},
			"start_line": {Type: gemini.SchemaInteger, Description: "First line for blame_context"},
			"end_line":   {Type: gemini.SchemaInteger, Description: "Last line for blame_context (at most 200 lines)"},
			"confirm_text": {
				Type:        gemini.SchemaString,
				Description: "Exact branch name required to force-delete an unmerged branch with destructive actions enabled",
			},
		},
		Required: []string{"action"},
	}
}

type gitOpsArgs struct {
	Action      string   `json:"action"`
	Staged      bool     `json:"staged"`
	Path        string   `json:"path"`
	HunkIndexes []int    `json:"hunk_indexes"`
	Paths       []string `json:"paths"`
	Message     string   `json:"message"`
	Sub         string   `json:"sub"`
	Name        string   `json:"name"`
	NewName     string   `json:"new_name"`
	Ref         string   `json:"ref"`
	Base        string   `json:"base"`
	StartLine   int      `json:"start_line"`
	EndLine     int      `json:"end_line"`
	ConfirmText string   `json:"confirm_text"`
}

// NeedsConfirmation keeps read-only actions (diff inspection, conflicts,
// history, blame, backup listing) approval-free.
func (t *GitOpsTool) NeedsConfirmation(raw json.RawMessage) bool {
	var in gitOpsArgs
	if err := json.Unmarshal(raw, &in); err != nil {
		return true
	}
	switch strings.TrimSpace(in.Action) {
	case "analyze_diff", "hunks", "split_commits", "conflicts", "pr_summary", "blame_context", "backups":
		return false
	case "branch":
		switch strings.TrimSpace(in.Sub) {
		case "", "list":
			return false
		}
		return true
	case "stash":
		switch strings.TrimSpace(in.Sub) {
		case "", "list", "show":
			return false
		}
		return true
	default:
		return true
	}
}

func (t *GitOpsTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var in gitOpsArgs
	if err := json.Unmarshal(raw, &in); err != nil {
		return Result{}, fmt.Errorf("invalid arguments: %w", err)
	}
	in.Action = strings.TrimSpace(in.Action)
	if in.Action == "" {
		return Result{Error: "action is required"}, nil
	}

	switch in.Action {
	case "analyze_diff":
		return t.analyzeDiff(ctx, in)
	case "hunks":
		return t.hunks(ctx, in)
	case "stage_hunks":
		return t.stageHunks(ctx, in)
	case "unstage":
		return t.unstage(ctx, in)
	case "split_commits":
		return t.splitCommits(ctx, in)
	case "semantic_commit":
		return t.semanticCommit(ctx, in)
	case "branch":
		return t.branch(ctx, in)
	case "stash":
		return t.stash(ctx, in)
	case "conflicts":
		return t.conflicts(ctx, in)
	case "pr_summary":
		return t.prSummary(ctx, in)
	case "blame_context":
		return t.blameContext(ctx, in)
	case "backups":
		return t.backups(ctx, in)
	default:
		return Result{Error: fmt.Sprintf("unknown action %q", in.Action)}, nil
	}
}

// --- diff inspection ----------------------------------------------------

const (
	largeChangeThreshold = 500
	secretCategory       = "SECRET?"
)

var categoryFixPattern = regexp.MustCompile(`(?i)\b(fix|bug)\b`)

func categoryForPath(p string) string {
	p = path.Clean(strings.TrimSpace(p))
	base := path.Base(p)
	switch {
	case strings.Contains(p, "migrations/") || strings.HasPrefix(p, "migrations/"):
		return "migration"
	case base == "go.mod", base == "go.sum", base == "package.json",
		base == "package-lock.json", base == "yarn.lock", base == "pnpm-lock.yaml",
		base == "Cargo.lock", base == "Cargo.toml", base == "poetry.lock",
		base == "requirements.txt", base == "Pipfile.lock":
		return "deps"
	case strings.HasSuffix(base, "_test.go"), strings.Contains(p, "/test/"),
		strings.Contains(base, ".spec."):
		return "test"
	case strings.HasSuffix(base, ".md"), strings.HasPrefix(p, "docs/"), strings.Contains(p, "/docs/"):
		return "docs"
	case base == "Makefile", strings.HasPrefix(base, "Dockerfile"),
		strings.HasPrefix(p, ".github/"), strings.Contains(p, "/.github/"),
		strings.HasPrefix(base, ".env"), strings.HasSuffix(base, ".yaml"),
		strings.HasSuffix(base, ".yml"), strings.HasSuffix(base, ".toml"):
		return "config"
	default:
		return "code"
	}
}

func statsTable(stats []git.FileStat) string {
	var sb strings.Builder
	for _, stat := range stats {
		_, _ = fmt.Fprintf(&sb, "%s  %s  %s  [%s]\n", stat.Status, statCounts(stat), statPath(stat), categoryForPath(stat.Path))
	}
	return sb.String()
}

func statCounts(stat git.FileStat) string {
	if stat.Binary {
		return "+0 -0"
	}
	return fmt.Sprintf("+%d -%d", stat.Added, stat.Deleted)
}

func statPath(stat git.FileStat) string {
	if stat.OldPath != "" {
		return stat.OldPath + " -> " + stat.Path
	}
	return stat.Path
}

func statFlags(ctx context.Context, client *git.Client, stat git.FileStat, staged bool) []string {
	var flags []string
	category := categoryForPath(stat.Path)
	if category == "migration" {
		flags = append(flags, "RISK:migration")
	}
	if category == "deps" {
		flags = append(flags, "RISK:deps")
	}
	if stat.Added+stat.Deleted > largeChangeThreshold {
		flags = append(flags, "RISK:large")
	}
	if !stat.Binary && stat.Status != "D" {
		if diff, err := client.DiffFile(ctx, stat.Path, staged); err == nil {
			if git.ContainsSecret(git.DiffAddedText(diff)) {
				flags = append(flags, secretCategory)
			}
		}
	}
	return flags
}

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
	return truncated(sb.String()), nil
}

// --- staging ------------------------------------------------------------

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
		for _, idx := range indexes {
			if err := t.gitClient.ApplyCached(ctx, hunks[idx].Patch, false); err != nil {
				return Result{Error: fmt.Sprintf("stage hunk #%d: %v", idx, err)}, nil
			}
		}
		staged, err := t.gitClient.DiffNumstat(ctx, true)
		if err != nil {
			return Result{Error: err.Error()}, nil
		}
		content := fmt.Sprintf("staged hunk(s) %s from %s\n%s", indexList(indexes), p, statsTable(staged))
		return truncated(content), nil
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

// --- commit planning ----------------------------------------------------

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
	stats, err := t.gitClient.DiffNumstat(ctx, true)
	staged := true
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if len(stats) == 0 {
		stats, err = t.gitClient.DiffNumstat(ctx, false)
		if err != nil {
			return Result{Error: err.Error()}, nil
		}
		staged = false
	}
	if len(stats) == 0 {
		return Result{Content: "no changes to split"}, nil
	}

	diff, err := t.gitClient.Diff(ctx, staged)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	hasFix := categoryFixPattern.MatchString(diff)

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
	return truncated(sb.String()), nil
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

var commitMessagePattern = regexp.MustCompile(`^(feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert)(\([a-z0-9._/-]+\))?!?: .{1,72}$`)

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

// --- branches -----------------------------------------------------------

func (t *GitOpsTool) branch(ctx context.Context, in gitOpsArgs) (Result, error) {
	sub := strings.TrimSpace(in.Sub)
	if sub == "" {
		sub = "list"
	}
	switch sub {
	case "list":
		branches, err := t.gitClient.Branches(ctx)
		if err != nil {
			return Result{Error: err.Error()}, nil
		}
		var sb strings.Builder
		for _, b := range branches {
			mark := " "
			if b.Current {
				mark = "*"
			}
			upstream := b.Upstream
			if upstream == "" {
				upstream = "no upstream"
			}
			_, _ = fmt.Fprintf(&sb, "%s %s  %s  ahead %d  behind %d\n", mark, b.Name, upstream, b.Ahead, b.Behind)
		}
		return Result{Content: sb.String()}, nil
	case "create":
		if err := requireName(in.Name, "branch name"); err != nil {
			return Result{Error: err.Error()}, nil
		}
		if err := t.gitClient.BranchCreate(ctx, git.BranchOptions{Name: in.Name, Switch: true}); err != nil {
			return Result{Error: err.Error()}, nil
		}
		return Result{Content: "created and switched to " + in.Name}, nil
	case "switch":
		if err := requireName(in.Name, "branch name"); err != nil {
			return Result{Error: err.Error()}, nil
		}
		if err := t.gitClient.Switch(ctx, in.Name); err != nil {
			return Result{Error: err.Error()}, nil
		}
		return Result{Content: "switched to " + in.Name}, nil
	case "rename":
		if err := requireName(in.Name, "branch name"); err != nil {
			return Result{Error: err.Error()}, nil
		}
		if err := requireName(in.NewName, "new branch name"); err != nil {
			return Result{Error: err.Error()}, nil
		}
		if t.policy.protected(in.Name) || t.policy.protected(in.NewName) {
			return Result{Error: fmt.Sprintf("branch %q is protected and cannot be renamed", in.Name)}, nil
		}
		if err := t.gitClient.BranchRename(ctx, in.Name, in.NewName); err != nil {
			return Result{Error: err.Error()}, nil
		}
		return Result{Content: "renamed " + in.Name + " to " + in.NewName}, nil
	case "delete":
		return t.deleteBranch(ctx, in)
	default:
		return Result{Error: fmt.Sprintf("unknown branch sub-action %q", sub)}, nil
	}
}

func (t *GitOpsTool) deleteBranch(ctx context.Context, in gitOpsArgs) (Result, error) {
	if err := requireName(in.Name, "branch name"); err != nil {
		return Result{Error: err.Error()}, nil
	}
	if t.policy.protected(in.Name) {
		return Result{Error: fmt.Sprintf("branch %q is protected and cannot be deleted", in.Name)}, nil
	}
	if !t.policy.AllowDestructive {
		if err := t.gitClient.BranchDelete(ctx, in.Name, false); err != nil {
			return Result{Error: fmt.Sprintf("branch %q is not fully merged; merge it first or enable git.allow_destructive: %v", in.Name, err)}, nil
		}
		return Result{Content: "deleted merged branch " + in.Name}, nil
	}
	if strings.TrimSpace(in.ConfirmText) != in.Name {
		return Result{Error: fmt.Sprintf("confirm_text must exactly match the branch name %q to force-delete it", in.Name)}, nil
	}
	backup, err := t.gitClient.CreateBackup(ctx, "branch-"+in.Name)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if err := t.gitClient.BranchDelete(ctx, in.Name, true); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: fmt.Sprintf("force-deleted branch %s (backup: %s)", in.Name, backup)}, nil
}

// --- stashes ------------------------------------------------------------

func (t *GitOpsTool) stash(ctx context.Context, in gitOpsArgs) (Result, error) {
	sub := strings.TrimSpace(in.Sub)
	if sub == "" {
		sub = "list"
	}
	ref := strings.TrimSpace(in.Ref)
	if ref == "" {
		ref = "stash@{0}"
	}
	switch sub {
	case "list":
		entries, err := t.gitClient.StashList(ctx)
		if err != nil {
			return Result{Error: err.Error()}, nil
		}
		if len(entries) == 0 {
			return Result{Content: "no stashes"}, nil
		}
		var sb strings.Builder
		for _, entry := range entries {
			_, _ = fmt.Fprintf(&sb, "%s %s\n", entry.Ref, entry.Message)
		}
		return Result{Content: sb.String()}, nil
	case "show":
		patch, err := t.gitClient.StashShow(ctx, ref)
		if err != nil {
			return Result{Error: err.Error()}, nil
		}
		return truncated(patch), nil
	case "push":
		message := strings.TrimSpace(in.Name)
		if message == "" {
			message = strings.TrimSpace(in.Message)
		}
		if err := t.gitClient.Stash(ctx, git.StashOptions{Action: "push", Message: message}); err != nil {
			return Result{Error: err.Error()}, nil
		}
		if message == "" {
			return Result{Content: "stashed changes"}, nil
		}
		return Result{Content: "stashed changes: " + message}, nil
	case "apply", "pop":
		if err := t.gitClient.StashApply(ctx, ref, sub == "pop"); err != nil {
			return Result{Error: err.Error()}, nil
		}
		action := "applied"
		if sub == "pop" {
			action = "popped"
		}
		return Result{Content: action + " " + ref}, nil
	case "drop":
		sha, err := t.gitClient.ResolveRef(ctx, ref)
		if err != nil {
			return Result{Error: err.Error()}, nil
		}
		backup, err := t.gitClient.RecordBackup(ctx, "stash-"+ref, sha)
		if err != nil {
			return Result{Error: err.Error()}, nil
		}
		if err := t.gitClient.StashDrop(ctx, ref); err != nil {
			return Result{Error: err.Error()}, nil
		}
		return Result{Content: fmt.Sprintf("dropped %s (backup: %s)", ref, backup)}, nil
	default:
		return Result{Error: fmt.Sprintf("unknown stash sub-action %q", sub)}, nil
	}
}

// --- conflicts ----------------------------------------------------------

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

func limitLines(text string, limit int) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) > limit {
		return strings.Join(lines[:limit], "\n") + fmt.Sprintf("\n… +%d lines\n", len(lines)-limit)
	}
	return strings.Join(lines, "\n") + "\n"
}

// --- pull request summary ----------------------------------------------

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

func shortHash(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

func (t *GitOpsTool) prSummary(ctx context.Context, in gitOpsArgs) (Result, error) {
	base, err := t.baseRef(ctx, in.Base)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	mergeBase, err := t.gitClient.MergeBase(ctx, base, "HEAD")
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	rangeSpec := mergeBase + "..HEAD"
	logs, err := t.gitClient.LogRange(ctx, rangeSpec, 50)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	stats, err := t.gitClient.DiffRangeNumstat(ctx, rangeSpec)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	diff, err := t.gitClient.DiffRange(ctx, rangeSpec)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}

	title := "chore: update project"
	if len(logs) > 0 {
		title = logs[0].Message
	}

	var sb strings.Builder
	sb.WriteString("## Title (suggested)\n\n")
	sb.WriteString(title + "\n\n")

	sb.WriteString("## Summary\n\n")
	if len(logs) == 0 {
		sb.WriteString("- no commits ahead of " + base + "\n")
	} else {
		for _, entry := range logs {
			_, _ = fmt.Fprintf(&sb, "- %s %s\n", shortHash(entry.Hash), entry.Message)
		}
	}

	sb.WriteString("\n## Changes\n\n")
	if len(stats) == 0 {
		sb.WriteString("No file changes.\n")
	} else {
		sb.WriteString("| File | Category | +/- |\n| --- | --- | --- |\n")
		for _, stat := range stats {
			_, _ = fmt.Fprintf(&sb, "| %s | %s | %s |\n", stat.Path, categoryForPath(stat.Path), statCounts(stat))
		}
	}

	sb.WriteString("\n## Risks\n\n")
	risks := prRisks(stats, diff)
	if len(risks) == 0 {
		sb.WriteString("- none detected\n")
	} else {
		for _, risk := range risks {
			sb.WriteString("- " + risk + "\n")
		}
	}

	sb.WriteString("\n## Testing\n\n")
	var tests []string
	for _, stat := range stats {
		if categoryForPath(stat.Path) == "test" {
			tests = append(tests, stat.Path)
		}
	}
	if len(tests) == 0 {
		sb.WriteString("no test changes\n")
	} else {
		sort.Strings(tests)
		for _, file := range tests {
			sb.WriteString("- " + file + "\n")
		}
	}

	return truncated(sb.String()), nil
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

// --- blame --------------------------------------------------------------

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

// --- backups ------------------------------------------------------------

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

func requireName(value, what string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s is required", what)
	}
	return nil
}
