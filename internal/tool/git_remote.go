package tool

import (
	"context"
	"encoding/json"

	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
)

// GitPushTool pushes the current branch.
type GitPushTool struct {
	spec
	gitClient *git.Client
	policy    GitOpsPolicy
}

// NewGitPush constructs the push tool.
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
			schema: &llm.Schema{
				Type: llm.SchemaObject,
				Properties: map[string]*llm.Schema{
					"remote":       {Type: llm.SchemaString, Description: "Remote name (default 'origin')"},
					"branch":       {Type: llm.SchemaString, Description: "Branch name (default: current branch)"},
					"set_upstream": {Type: llm.SchemaBoolean, Description: "Set upstream (-u)"},
				},
			},
		},
		gitClient: gitClient,
		policy:    policy,
	}
}

// Run pushes a branch.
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

// GitPullTool pulls the current branch.
type GitPullTool struct {
	spec
	gitClient *git.Client
}

// NewGitPull constructs the pull tool.
func NewGitPull(gitClient *git.Client) *GitPullTool {
	return &GitPullTool{
		spec: spec{
			name:        "git_pull",
			description: "Pull from remote (requires confirmation)",
			confirm:     true,
			schema: &llm.Schema{
				Type: llm.SchemaObject,
				Properties: map[string]*llm.Schema{
					"remote": {Type: llm.SchemaString, Description: "Remote name (default 'origin')"},
					"branch": {Type: llm.SchemaString, Description: "Branch name (default: current branch)"},
				},
			},
		},
		gitClient: gitClient,
	}
}

// Run pulls a branch.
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

// GitFetchTool fetches remote refs.
type GitFetchTool struct {
	spec
	gitClient *git.Client
}

// NewGitFetch constructs the fetch tool.
func NewGitFetch(gitClient *git.Client) *GitFetchTool {
	return &GitFetchTool{
		spec: spec{
			name:        "git_fetch",
			description: "Fetch from remote without merging",
			confirm:     true,
			schema: &llm.Schema{
				Type: llm.SchemaObject,
				Properties: map[string]*llm.Schema{
					"remote": {Type: llm.SchemaString, Description: "Remote name (default 'origin')"},
				},
			},
		},
		gitClient: gitClient,
	}
}

// Run fetches a remote.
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
