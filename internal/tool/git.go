package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/git"
)

type GitStatusTool struct {
	gitClient *git.Client
}

func NewGitStatus(gitClient *git.Client) *GitStatusTool {
	return &GitStatusTool{gitClient: gitClient}
}
func (t *GitStatusTool) Name() string               { return "git_status" }
func (t *GitStatusTool) Description() string        { return "Get working tree status" }
func (t *GitStatusTool) RequiresConfirmation() bool { return false }
func (t *GitStatusTool) Schema() *gemini.Schema {
	return &gemini.Schema{Type: gemini.SchemaObject, Description: "No parameters required"}
}
func (t *GitStatusTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	out, err := t.gitClient.Status(ctx)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if strings.TrimSpace(out) == "" {
		out = "working tree clean"
	}
	return Result{Content: out}, nil
}

type GitDiffTool struct {
	gitClient *git.Client
}

func NewGitDiff(gitClient *git.Client) *GitDiffTool {
	return &GitDiffTool{gitClient: gitClient}
}
func (t *GitDiffTool) Name() string               { return "git_diff" }
func (t *GitDiffTool) Description() string        { return "Get git diff (staged or unstaged)" }
func (t *GitDiffTool) RequiresConfirmation() bool { return false }
func (t *GitDiffTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type: gemini.SchemaObject,
		Properties: map[string]*gemini.Schema{
			"staged": {Type: gemini.SchemaBoolean, Description: "Show staged diff if true"},
		},
	}
}
func (t *GitDiffTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	var in struct {
		Staged bool `json:"staged"`
	}
	_ = json.Unmarshal(args, &in)
	out, err := t.gitClient.Diff(ctx, in.Staged)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if strings.TrimSpace(out) == "" {
		out = "no diff"
	}
	return truncated(out), nil
}

const maxDiffBytes = 100 << 10

func truncated(out string) Result {
	if len(out) <= maxDiffBytes {
		return Result{Content: out}
	}
	return Result{Content: strings.ToValidUTF8(out[:maxDiffBytes], ""), Truncated: true}
}

type GitLogTool struct {
	gitClient *git.Client
}

func NewGitLog(gitClient *git.Client) *GitLogTool {
	return &GitLogTool{gitClient: gitClient}
}
func (t *GitLogTool) Name() string               { return "git_log" }
func (t *GitLogTool) Description() string        { return "Get recent git commit log" }
func (t *GitLogTool) RequiresConfirmation() bool { return false }
func (t *GitLogTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type: gemini.SchemaObject,
		Properties: map[string]*gemini.Schema{
			"limit": {Type: gemini.SchemaInteger, Description: "Number of commits to show (default 10)"},
		},
	}
}
func (t *GitLogTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	var in struct {
		Limit int `json:"limit"`
	}
	_ = json.Unmarshal(args, &in)
	logs, err := t.gitClient.Log(ctx, in.Limit)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	var sb strings.Builder
	for _, l := range logs {
		_, _ = fmt.Fprintf(&sb, "%s (%s) %s: %s\n", l.Hash[:7], l.Date, l.Author, l.Message)
	}
	return Result{Content: sb.String()}, nil
}

type GitCommitTool struct {
	gitClient *git.Client
}

func NewGitCommit(gitClient *git.Client) *GitCommitTool {
	return &GitCommitTool{gitClient: gitClient}
}
func (t *GitCommitTool) Name() string { return "git_commit" }
func (t *GitCommitTool) Description() string {
	return "Commit staged changes. Call git_add first to stage files"
}
func (t *GitCommitTool) RequiresConfirmation() bool { return true }
func (t *GitCommitTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type: gemini.SchemaObject,
		Properties: map[string]*gemini.Schema{
			"message": {Type: gemini.SchemaString, Description: "Commit message"},
			"all":     {Type: gemini.SchemaBoolean, Description: "Stage all tracked modified/deleted files (-a)"},
		},
		Required: []string{"message"},
	}
}
func (t *GitCommitTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	var in struct {
		Message string `json:"message"`
		All     bool   `json:"all"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return Result{}, fmt.Errorf("invalid arguments: %w", err)
	}
	err := t.gitClient.Commit(ctx, git.CommitOptions{Message: in.Message, All: in.All})
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: fmt.Sprintf("Successfully committed with message: %s", in.Message)}, nil
}

type GitPushTool struct {
	gitClient *git.Client
	policy    GitOpsPolicy
}

func NewGitPush(gitClient *git.Client, policies ...GitOpsPolicy) *GitPushTool {
	policy := DefaultGitOpsPolicy()
	if len(policies) > 0 {
		policy = policies[0]
	}
	if policy.ProtectedBranches == nil {
		policy.ProtectedBranches = DefaultGitOpsPolicy().ProtectedBranches
	}
	return &GitPushTool{gitClient: gitClient, policy: policy}
}
func (t *GitPushTool) Name() string               { return "git_push" }
func (t *GitPushTool) Description() string        { return "Push branch to remote (requires confirmation)" }
func (t *GitPushTool) RequiresConfirmation() bool { return true }
func (t *GitPushTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type: gemini.SchemaObject,
		Properties: map[string]*gemini.Schema{
			"remote":       {Type: gemini.SchemaString, Description: "Remote name (default 'origin')"},
			"branch":       {Type: gemini.SchemaString, Description: "Branch name (default: current branch)"},
			"set_upstream": {Type: gemini.SchemaBoolean, Description: "Set upstream (-u)"},
		},
	}
}
func (t *GitPushTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	var in struct {
		Remote      string `json:"remote"`
		Branch      string `json:"branch"`
		SetUpstream bool   `json:"set_upstream"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return Result{}, fmt.Errorf("invalid arguments: %w", err)
	}
	err := t.gitClient.Push(ctx, git.PushOptions{Remote: in.Remote, Branch: in.Branch, SetUpstream: in.SetUpstream})
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if t.policy.protected(in.Branch) {
		return Result{Content: "Successfully pushed to remote (protected branch)"}, nil
	}
	return Result{Content: "Successfully pushed to remote"}, nil
}

type GitPullTool struct {
	gitClient *git.Client
}

func NewGitPull(gitClient *git.Client) *GitPullTool {
	return &GitPullTool{gitClient: gitClient}
}
func (t *GitPullTool) Name() string               { return "git_pull" }
func (t *GitPullTool) Description() string        { return "Pull from remote (requires confirmation)" }
func (t *GitPullTool) RequiresConfirmation() bool { return true }
func (t *GitPullTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type: gemini.SchemaObject,
		Properties: map[string]*gemini.Schema{
			"remote": {Type: gemini.SchemaString, Description: "Remote name (default 'origin')"},
			"branch": {Type: gemini.SchemaString, Description: "Branch name (default: current branch)"},
		},
	}
}
func (t *GitPullTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	var in struct {
		Remote string `json:"remote"`
		Branch string `json:"branch"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return Result{}, fmt.Errorf("invalid arguments: %w", err)
	}
	err := t.gitClient.Pull(ctx, git.PullOptions{Remote: in.Remote, Branch: in.Branch})
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: "Successfully pulled from remote"}, nil
}

type GitBranchesTool struct {
	gitClient *git.Client
}

func NewGitBranches(gitClient *git.Client) *GitBranchesTool {
	return &GitBranchesTool{gitClient: gitClient}
}
func (t *GitBranchesTool) Name() string               { return "git_branches" }
func (t *GitBranchesTool) Description() string        { return "List local branches; * marks the current one" }
func (t *GitBranchesTool) RequiresConfirmation() bool { return false }
func (t *GitBranchesTool) Schema() *gemini.Schema {
	return &gemini.Schema{Type: gemini.SchemaObject}
}
func (t *GitBranchesTool) Run(ctx context.Context, _ json.RawMessage) (Result, error) {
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
		_, _ = fmt.Fprintf(&sb, "%s %s %s\n", mark, b.Name, b.Upstream)
	}
	return Result{Content: sb.String()}, nil
}

type GitAddTool struct {
	gitClient *git.Client
}

func NewGitAdd(gitClient *git.Client) *GitAddTool {
	return &GitAddTool{gitClient: gitClient}
}
func (t *GitAddTool) Name() string { return "git_add" }
func (t *GitAddTool) Description() string {
	return "Stage files, including new ones, for the next commit"
}
func (t *GitAddTool) RequiresConfirmation() bool { return true }
func (t *GitAddTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type: gemini.SchemaObject,
		Properties: map[string]*gemini.Schema{
			"paths": {
				Type:        gemini.SchemaArray,
				Items:       &gemini.Schema{Type: gemini.SchemaString},
				Description: "Repository-relative paths to stage; use [\".\"] for everything",
			},
		},
		Required: []string{"paths"},
	}
}
func (t *GitAddTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	var in struct {
		Paths []string `json:"paths"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return Result{}, fmt.Errorf("invalid arguments: %w", err)
	}
	// The client stages everything for an empty list; never do that by accident.
	if len(in.Paths) == 0 {
		return Result{Error: "paths is required"}, nil
	}
	if err := t.gitClient.Add(ctx, in.Paths); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: "Staged: " + strings.Join(in.Paths, ", ")}, nil
}

type GitSwitchTool struct {
	gitClient *git.Client
}

func NewGitSwitch(gitClient *git.Client) *GitSwitchTool {
	return &GitSwitchTool{gitClient: gitClient}
}
func (t *GitSwitchTool) Name() string               { return "git_switch" }
func (t *GitSwitchTool) Description() string        { return "Switch branch, optionally creating it first" }
func (t *GitSwitchTool) RequiresConfirmation() bool { return true }
func (t *GitSwitchTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type: gemini.SchemaObject,
		Properties: map[string]*gemini.Schema{
			"branch": {Type: gemini.SchemaString, Description: "Branch name"},
			"create": {Type: gemini.SchemaBoolean, Description: "Create the branch first"},
		},
		Required: []string{"branch"},
	}
}
func (t *GitSwitchTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	var in struct {
		Branch string `json:"branch"`
		Create bool   `json:"create"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return Result{}, fmt.Errorf("invalid arguments: %w", err)
	}
	var err error
	if in.Create {
		err = t.gitClient.BranchCreate(ctx, git.BranchOptions{Name: in.Branch, Switch: true})
	} else {
		err = t.gitClient.Switch(ctx, in.Branch)
	}
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: "Switched to " + in.Branch}, nil
}

type GitStashTool struct {
	gitClient *git.Client
}

func NewGitStash(gitClient *git.Client) *GitStashTool {
	return &GitStashTool{gitClient: gitClient}
}
func (t *GitStashTool) Name() string               { return "git_stash" }
func (t *GitStashTool) Description() string        { return "Stash changes (push) or restore them (pop)" }
func (t *GitStashTool) RequiresConfirmation() bool { return true }
func (t *GitStashTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type: gemini.SchemaObject,
		Properties: map[string]*gemini.Schema{
			"action":  {Type: gemini.SchemaString, Enum: []string{"push", "pop"}},
			"message": {Type: gemini.SchemaString, Description: "Stash message (push only)"},
		},
		Required: []string{"action"},
	}
}
func (t *GitStashTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	var in struct {
		Action  string `json:"action"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return Result{}, fmt.Errorf("invalid arguments: %w", err)
	}
	if err := t.gitClient.Stash(ctx, git.StashOptions{Action: in.Action, Message: in.Message}); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: "Stash " + in.Action + " done"}, nil
}

type GitFetchTool struct {
	gitClient *git.Client
}

func NewGitFetch(gitClient *git.Client) *GitFetchTool {
	return &GitFetchTool{gitClient: gitClient}
}
func (t *GitFetchTool) Name() string               { return "git_fetch" }
func (t *GitFetchTool) Description() string        { return "Fetch from remote without merging" }
func (t *GitFetchTool) RequiresConfirmation() bool { return true }
func (t *GitFetchTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type: gemini.SchemaObject,
		Properties: map[string]*gemini.Schema{
			"remote": {Type: gemini.SchemaString, Description: "Remote name (default 'origin')"},
		},
	}
}
func (t *GitFetchTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	var in struct {
		Remote string `json:"remote"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return Result{}, fmt.Errorf("invalid arguments: %w", err)
	}
	if err := t.gitClient.Fetch(ctx, in.Remote); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: "Fetched from remote"}, nil
}
