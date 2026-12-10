package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
)

// GitStatusTool reports the working tree status.
type GitStatusTool struct {
	spec
	gitClient *git.Client
}

// NewGitStatus constructs the status tool.
func NewGitStatus(gitClient *git.Client) *GitStatusTool {
	return &GitStatusTool{
		spec: spec{
			name:        "git_status",
			description: "Get working tree status",
			schema:      &llm.Schema{Type: llm.SchemaObject, Description: "No parameters required"},
		},
		gitClient: gitClient,
	}
}

// Run reports git status.
func (t *GitStatusTool) Run(ctx context.Context, _ json.RawMessage) (Result, error) {
	out, err := t.gitClient.Status(ctx)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if strings.TrimSpace(out) == "" {
		out = "working tree clean"
	}
	return Result{Content: out}, nil
}

// GitDiffTool shows the diff of the working tree or a revision.
type GitDiffTool struct {
	spec
	gitClient *git.Client
}

// NewGitDiff constructs the diff tool.
func NewGitDiff(gitClient *git.Client) *GitDiffTool {
	return &GitDiffTool{
		spec: spec{
			name:        "git_diff",
			description: "Get git diff (staged or unstaged)",
			schema: &llm.Schema{
				Type: llm.SchemaObject,
				Properties: map[string]*llm.Schema{
					"staged": {Type: llm.SchemaBoolean, Description: "Show staged diff if true"},
				},
			},
		},
		gitClient: gitClient,
	}
}

// Run reports a diff.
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
	return truncated(git.MaskSecrets(out)), nil
}

// GitLogTool shows recent commits.
type GitLogTool struct {
	spec
	gitClient *git.Client
}

// NewGitLog constructs the log tool.
func NewGitLog(gitClient *git.Client) *GitLogTool {
	return &GitLogTool{
		spec: spec{
			name:        "git_log",
			description: "Get recent git commit log",
			schema: &llm.Schema{
				Type: llm.SchemaObject,
				Properties: map[string]*llm.Schema{
					"limit": {Type: llm.SchemaInteger, Description: "Number of commits to show (default 10)"},
				},
			},
		},
		gitClient: gitClient,
	}
}

// Run reports the log.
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

// GitBranchesTool lists local branches.
type GitBranchesTool struct {
	spec
	gitClient *git.Client
}

// NewGitBranches constructs the branches tool.
func NewGitBranches(gitClient *git.Client) *GitBranchesTool {
	return &GitBranchesTool{
		spec: spec{
			name:        "git_branches",
			description: "List local branches; * marks the current one",
			schema:      &llm.Schema{Type: llm.SchemaObject},
		},
		gitClient: gitClient,
	}
}

// Run lists branches.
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
