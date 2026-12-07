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
	spec
	gitClient *git.Client
}

func NewGitStatus(gitClient *git.Client) *GitStatusTool {
	return &GitStatusTool{
		spec: spec{
			name:        "git_status",
			description: "Get working tree status",
			schema:      &gemini.Schema{Type: gemini.SchemaObject, Description: "No parameters required"},
		},
		gitClient: gitClient,
	}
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
	spec
	gitClient *git.Client
}

func NewGitDiff(gitClient *git.Client) *GitDiffTool {
	return &GitDiffTool{
		spec: spec{
			name:        "git_diff",
			description: "Get git diff (staged or unstaged)",
			schema: &gemini.Schema{
				Type: gemini.SchemaObject,
				Properties: map[string]*gemini.Schema{
					"staged": {Type: gemini.SchemaBoolean, Description: "Show staged diff if true"},
				},
			},
		},
		gitClient: gitClient,
	}
}
func (t *GitDiffTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	in := decodeArgsLenient[struct {
		Staged bool `json:"staged"`
	}](args)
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
	spec
	gitClient *git.Client
}

func NewGitLog(gitClient *git.Client) *GitLogTool {
	return &GitLogTool{
		spec: spec{
			name:        "git_log",
			description: "Get recent git commit log",
			schema: &gemini.Schema{
				Type: gemini.SchemaObject,
				Properties: map[string]*gemini.Schema{
					"limit": {Type: gemini.SchemaInteger, Description: "Number of commits to show (default 10)"},
				},
			},
		},
		gitClient: gitClient,
	}
}
func (t *GitLogTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	in := decodeArgsLenient[struct {
		Limit int `json:"limit"`
	}](args)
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
	spec
	gitClient *git.Client
}

func NewGitCommit(gitClient *git.Client) *GitCommitTool {
	return &GitCommitTool{
		spec: spec{
			name:        "git_commit",
			description: "Commit staged changes. Call git_add first to stage files",
			confirm:     true,
			schema: &gemini.Schema{
				Type: gemini.SchemaObject,
				Properties: map[string]*gemini.Schema{
					"message": {Type: gemini.SchemaString, Description: "Commit message"},
					"all":     {Type: gemini.SchemaBoolean, Description: "Stage all tracked modified/deleted files (-a)"},
				},
				Required: []string{"message"},
			},
		},
		gitClient: gitClient,
	}
}
func (t *GitCommitTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	in, err := decodeArgs[struct {
		Message string `json:"message"`
		All     bool   `json:"all"`
	}](args)
	if err != nil {
		return Result{}, err
	}
	err = t.gitClient.Commit(ctx, git.CommitOptions{Message: in.Message, All: in.All})
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: fmt.Sprintf("Successfully committed with message: %s", in.Message)}, nil
}

type GitPushTool struct {
	spec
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
	return &GitPushTool{
		spec: spec{
			name:        "git_push",
			description: "Push branch to remote (requires confirmation)",
			confirm:     true,
			schema: &gemini.Schema{
				Type: gemini.SchemaObject,
				Properties: map[string]*gemini.Schema{
					"remote":       {Type: gemini.SchemaString, Description: "Remote name (default 'origin')"},
					"branch":       {Type: gemini.SchemaString, Description: "Branch name (default: current branch)"},
					"set_upstream": {Type: gemini.SchemaBoolean, Description: "Set upstream (-u)"},
				},
			},
		},
		gitClient: gitClient,
		policy:    policy,
	}
}
func (t *GitPushTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	in, err := decodeArgs[struct {
		Remote      string `json:"remote"`
		Branch      string `json:"branch"`
		SetUpstream bool   `json:"set_upstream"`
	}](args)
	if err != nil {
		return Result{}, err
	}
	err = t.gitClient.Push(ctx, git.PushOptions{Remote: in.Remote, Branch: in.Branch, SetUpstream: in.SetUpstream})
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if t.policy.protected(in.Branch) {
		return Result{Content: "Successfully pushed to remote (protected branch)"}, nil
	}
	return Result{Content: "Successfully pushed to remote"}, nil
}

type GitPullTool struct {
	spec
	gitClient *git.Client
}

func NewGitPull(gitClient *git.Client) *GitPullTool {
	return &GitPullTool{
		spec: spec{
			name:        "git_pull",
			description: "Pull from remote (requires confirmation)",
			confirm:     true,
			schema: &gemini.Schema{
				Type: gemini.SchemaObject,
				Properties: map[string]*gemini.Schema{
					"remote": {Type: gemini.SchemaString, Description: "Remote name (default 'origin')"},
					"branch": {Type: gemini.SchemaString, Description: "Branch name (default: current branch)"},
				},
			},
		},
		gitClient: gitClient,
	}
}
func (t *GitPullTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	in, err := decodeArgs[struct {
		Remote string `json:"remote"`
		Branch string `json:"branch"`
	}](args)
	if err != nil {
		return Result{}, err
	}
	err = t.gitClient.Pull(ctx, git.PullOptions{Remote: in.Remote, Branch: in.Branch})
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: "Successfully pulled from remote"}, nil
}

type GitBranchesTool struct {
	spec
	gitClient *git.Client
}

func NewGitBranches(gitClient *git.Client) *GitBranchesTool {
	return &GitBranchesTool{
		spec: spec{
			name:        "git_branches",
			description: "List local branches; * marks the current one",
			schema:      &gemini.Schema{Type: gemini.SchemaObject},
		},
		gitClient: gitClient,
	}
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
	spec
	gitClient *git.Client
}

func NewGitAdd(gitClient *git.Client) *GitAddTool {
	return &GitAddTool{
		spec: spec{
			name:        "git_add",
			description: "Stage files, including new ones, for the next commit",
			confirm:     true,
			schema: &gemini.Schema{
				Type: gemini.SchemaObject,
				Properties: map[string]*gemini.Schema{
					"paths": {
						Type:        gemini.SchemaArray,
						Items:       &gemini.Schema{Type: gemini.SchemaString},
						Description: "Repository-relative paths to stage; use [\".\"] for everything",
					},
				},
				Required: []string{"paths"},
			},
		},
		gitClient: gitClient,
	}
}
func (t *GitAddTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	in, err := decodeArgs[struct {
		Paths []string `json:"paths"`
	}](args)
	if err != nil {
		return Result{}, err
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
	spec
	gitClient *git.Client
}

func NewGitSwitch(gitClient *git.Client) *GitSwitchTool {
	return &GitSwitchTool{
		spec: spec{
			name:        "git_switch",
			description: "Switch branch, optionally creating it first",
			confirm:     true,
			schema: &gemini.Schema{
				Type: gemini.SchemaObject,
				Properties: map[string]*gemini.Schema{
					"branch": {Type: gemini.SchemaString, Description: "Branch name"},
					"create": {Type: gemini.SchemaBoolean, Description: "Create the branch first"},
				},
				Required: []string{"branch"},
			},
		},
		gitClient: gitClient,
	}
}
func (t *GitSwitchTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	in, err := decodeArgs[struct {
		Branch string `json:"branch"`
		Create bool   `json:"create"`
	}](args)
	if err != nil {
		return Result{}, err
	}
	var switchErr error
	if in.Create {
		switchErr = t.gitClient.BranchCreate(ctx, git.BranchOptions{Name: in.Branch, Switch: true})
	} else {
		switchErr = t.gitClient.Switch(ctx, in.Branch)
	}
	if switchErr != nil {
		return Result{Error: switchErr.Error()}, nil
	}
	return Result{Content: "Switched to " + in.Branch}, nil
}

type GitStashTool struct {
	spec
	gitClient *git.Client
}

func NewGitStash(gitClient *git.Client) *GitStashTool {
	return &GitStashTool{
		spec: spec{
			name:        "git_stash",
			description: "Stash changes (push) or restore them (pop)",
			confirm:     true,
			schema: &gemini.Schema{
				Type: gemini.SchemaObject,
				Properties: map[string]*gemini.Schema{
					"action":  {Type: gemini.SchemaString, Enum: []string{"push", "pop"}},
					"message": {Type: gemini.SchemaString, Description: "Stash message (push only)"},
				},
				Required: []string{"action"},
			},
		},
		gitClient: gitClient,
	}
}
func (t *GitStashTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	in, err := decodeArgs[struct {
		Action  string `json:"action"`
		Message string `json:"message"`
	}](args)
	if err != nil {
		return Result{}, err
	}
	if err := t.gitClient.Stash(ctx, git.StashOptions{Action: in.Action, Message: in.Message}); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: "Stash " + in.Action + " done"}, nil
}

type GitFetchTool struct {
	spec
	gitClient *git.Client
}

func NewGitFetch(gitClient *git.Client) *GitFetchTool {
	return &GitFetchTool{
		spec: spec{
			name:        "git_fetch",
			description: "Fetch from remote without merging",
			confirm:     true,
			schema: &gemini.Schema{
				Type: gemini.SchemaObject,
				Properties: map[string]*gemini.Schema{
					"remote": {Type: gemini.SchemaString, Description: "Remote name (default 'origin')"},
				},
			},
		},
		gitClient: gitClient,
	}
}
func (t *GitFetchTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	in, err := decodeArgs[struct {
		Remote string `json:"remote"`
	}](args)
	if err != nil {
		return Result{}, err
	}
	if err := t.gitClient.Fetch(ctx, in.Remote); err != nil {
		return Result{Error: err.Error()}, nil
	}
	return Result{Content: "Fetched from remote"}, nil
}
