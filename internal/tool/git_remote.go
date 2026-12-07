package tool

import (
	"context"
	"encoding/json"

	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/git"
)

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
