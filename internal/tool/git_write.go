package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/git"
)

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
