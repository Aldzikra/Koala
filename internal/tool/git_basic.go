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
