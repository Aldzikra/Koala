package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
)

// GitCommitTool creates a commit.
type GitCommitTool struct {
	spec
	gitClient *git.Client
}

// NewGitCommit constructs the commit tool.
func NewGitCommit(gitClient *git.Client) *GitCommitTool {
	return &GitCommitTool{
		spec: spec{
			name:        "git_commit",
			description: "Commit staged changes. Call git_add first to stage files",
			confirm:     true,
			schema: &llm.Schema{
				Type: llm.SchemaObject,
				Properties: map[string]*llm.Schema{
					"message": {Type: llm.SchemaString, Description: "Commit message"},
					"all":     {Type: llm.SchemaBoolean, Description: "Stage all tracked modified/deleted files (-a)"},
				},
				Required: []string{"message"},
			},
		},
		gitClient: gitClient,
	}
}

// Run creates a commit.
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

// GitAddTool stages files.
type GitAddTool struct {
	spec
	gitClient *git.Client
}

// NewGitAdd constructs the add tool.
func NewGitAdd(gitClient *git.Client) *GitAddTool {
	return &GitAddTool{
		spec: spec{
			name:        "git_add",
			description: "Stage files, including new ones, for the next commit",
			confirm:     true,
			schema: &llm.Schema{
				Type: llm.SchemaObject,
				Properties: map[string]*llm.Schema{
					"paths": {
						Type:        llm.SchemaArray,
						Items:       &llm.Schema{Type: llm.SchemaString},
						Description: "Repository-relative paths to stage; use [\".\"] for everything",
					},
				},
				Required: []string{"paths"},
			},
		},
		gitClient: gitClient,
	}
}

// Run stages files.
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
	content := "Staged: " + strings.Join(in.Paths, ", ")
	if status := stagedStatus(ctx, t.gitClient, in.Paths); status != "" {
		content += "\n" + status
	}
	return Result{Content: content}, nil
}

// stagedStatus reports each staged path with the status it has *after* the
// add, so a new file shows A instead of its earlier untracked U.
func stagedStatus(ctx context.Context, client *git.Client, paths []string) string {
	snapshot, err := client.StatusSnapshot(ctx)
	if err != nil {
		return ""
	}
	var out strings.Builder
	for _, file := range snapshot.Files {
		if !statusPathWanted(paths, file.Path) {
			continue
		}
		_, _ = fmt.Fprintf(&out, "%s%s %s\n", statusColumn(file.Index), statusColumn(file.Work), file.Path)
	}
	return strings.TrimSuffix(out.String(), "\n")
}

// statusColumn renders porcelain v2's "." (unchanged) as a space so the line
// matches the two-column status rows the renderer styles.
func statusColumn(code string) string {
	if code == "" || code == "." {
		return " "
	}
	return code
}

func statusPathWanted(paths []string, file string) bool {
	for _, raw := range paths {
		path := strings.TrimPrefix(strings.TrimSpace(raw), "./")
		if path == "" || path == "." || path == file || strings.HasPrefix(file, path+"/") {
			return true
		}
	}
	return false
}

// GitSwitchTool switches or creates a branch.
type GitSwitchTool struct {
	spec
	gitClient *git.Client
}

// NewGitSwitch constructs the switch tool.
func NewGitSwitch(gitClient *git.Client) *GitSwitchTool {
	return &GitSwitchTool{
		spec: spec{
			name:        "git_switch",
			description: "Switch branch, optionally creating it first",
			confirm:     true,
			schema: &llm.Schema{
				Type: llm.SchemaObject,
				Properties: map[string]*llm.Schema{
					"branch": {Type: llm.SchemaString, Description: "Branch name"},
					"create": {Type: llm.SchemaBoolean, Description: "Create the branch first"},
				},
				Required: []string{"branch"},
			},
		},
		gitClient: gitClient,
	}
}

// Run switches branches.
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

// GitStashTool saves or restores stashed changes.
type GitStashTool struct {
	spec
	gitClient *git.Client
}

// NewGitStash constructs the stash tool.
func NewGitStash(gitClient *git.Client) *GitStashTool {
	return &GitStashTool{
		spec: spec{
			name:        "git_stash",
			description: "Stash changes (push) or restore them (pop)",
			confirm:     true,
			schema: &llm.Schema{
				Type: llm.SchemaObject,
				Properties: map[string]*llm.Schema{
					"action":  {Type: llm.SchemaString, Enum: []string{"push", "pop"}},
					"message": {Type: llm.SchemaString, Description: "Stash message (push only)"},
				},
				Required: []string{"action"},
			},
		},
		gitClient: gitClient,
	}
}

// Run manages stashes.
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
