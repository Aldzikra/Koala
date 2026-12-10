// github.go defines the github_ops tool, its schema, and its action table.
package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/pkg/gh"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
)

// GitHubOptions narrows what github_ops may do.
type GitHubOptions struct {
	DefaultMerge        string
	RequireConfirmMerge bool
	ProtectedBranches   []string
}

// DefaultGitHubOptions is used when no configuration is supplied.
func DefaultGitHubOptions() GitHubOptions {
	return GitHubOptions{
		DefaultMerge:        "squash",
		RequireConfirmMerge: true,
		ProtectedBranches:   []string{"main", "master"},
	}
}

func (o GitHubOptions) protected(branch string) bool {
	branch = strings.TrimSpace(branch)
	for _, name := range o.ProtectedBranches {
		if strings.TrimSpace(name) == branch {
			return true
		}
	}
	return false
}

// GitHubOpsTool exposes pull requests and GitHub Actions through the gh CLI.
type GitHubOpsTool struct {
	spec
	client    *gh.Client
	gitClient *git.Client
	opts      GitHubOptions
}

// NewGitHubOps creates the GitHub tool. The client must be non-nil.
func NewGitHubOps(client *gh.Client, gitClient *git.Client, opts GitHubOptions) *GitHubOpsTool {
	if strings.TrimSpace(opts.DefaultMerge) == "" {
		opts.DefaultMerge = "squash"
	}
	if opts.ProtectedBranches == nil {
		opts.ProtectedBranches = DefaultGitHubOptions().ProtectedBranches
	}
	return &GitHubOpsTool{
		spec: spec{
			name:        "github_ops",
			description: "Work with GitHub pull requests and Actions through the gh CLI: read status, checks and comments, open or merge pull requests, and inspect or rerun workflows",
			confirm:     true,
			schema:      githubSchema(),
		},
		client:    client,
		gitClient: gitClient,
		opts:      opts,
	}
}

func githubSchema() *llm.Schema {
	str := func(desc string) *llm.Schema { return &llm.Schema{Type: llm.SchemaString, Description: desc} }
	list := func(desc string) *llm.Schema {
		return &llm.Schema{Type: llm.SchemaArray, Items: &llm.Schema{Type: llm.SchemaString}, Description: desc}
	}
	return &llm.Schema{
		Type: llm.SchemaObject,
		Properties: map[string]*llm.Schema{
			"action": {
				Type: llm.SchemaString,
				Enum: []string{
					"pr_status", "pr_list", "pr_create", "pr_comments", "pr_comment",
					"pr_ready", "pr_merge", "branch_cleanup", "branch_cleanup_all", "runs_list", "run_view", "run_rerun", "run_wait",
				},
				Description: "The GitHub workflow to run",
			},
			"number":        {Type: llm.SchemaInteger, Description: "Pull request number"},
			"title":         str("Pull request title (pr_create)"),
			"body":          str("Pull request body; empty means derive it from git_ops pr_summary"),
			"head":          str("Head branch (default: current branch)"),
			"base":          str("Base branch (default: the branch git would target)"),
			"draft":         {Type: llm.SchemaBoolean, Description: "Open the pull request as a draft"},
			"reviewers":     list("Reviewer logins to request"),
			"labels":        list("Labels to add"),
			"state":         str("Pull request state for pr_list: open, closed, merged, or all"),
			"limit":         {Type: llm.SchemaInteger, Description: "Maximum pull requests or runs to return"},
			"author":        str("Filter pull requests by author, for example @me"),
			"comment":       str("Discussion comment body (pr_comment)"),
			"method":        {Type: llm.SchemaString, Enum: []string{"squash", "merge", "rebase"}, Description: "Merge method (default from github.default_merge)"},
			"delete_branch": {Type: llm.SchemaBoolean, Description: "Delete the remote head branch after merging"},
			"force_checks":  {Type: llm.SchemaBoolean, Description: "Merge even when checks are failing or the review is not approved"},
			"confirm_text":  str("Exact pull request number required to force a merge"),
			"run_id":        {Type: llm.SchemaInteger, Description: "Workflow run database id"},
			"branch":        str("Filter runs by branch (runs_list), or the branch to delete (branch_cleanup; default: current)"),
			"local":         {Type: llm.SchemaBoolean, Description: "Delete the local branch (branch_cleanup; default true)"},
			"remote":        {Type: llm.SchemaBoolean, Description: "Delete the remote branch (branch_cleanup; default true)"},
			"workflow":      str("Filter runs by workflow name or file (runs_list)"),
			"failed_only":   {Type: llm.SchemaBoolean, Description: "Rerun only the failed jobs"},
			"timeout":       {Type: llm.SchemaInteger, Description: "Minutes to wait for a run (default 10, maximum 30)"},
		},
		Required: []string{"action"},
	}
}

type githubOpsArgs struct {
	Action       string   `json:"action"`
	Number       int      `json:"number"`
	Title        string   `json:"title"`
	Body         string   `json:"body"`
	Head         string   `json:"head"`
	Base         string   `json:"base"`
	Draft        bool     `json:"draft"`
	Reviewers    []string `json:"reviewers"`
	Labels       []string `json:"labels"`
	State        string   `json:"state"`
	Limit        int      `json:"limit"`
	Author       string   `json:"author"`
	Comment      string   `json:"comment"`
	Method       string   `json:"method"`
	DeleteBranch bool     `json:"delete_branch"`
	ForceChecks  bool     `json:"force_checks"`
	ConfirmText  string   `json:"confirm_text"`
	RunID        int64    `json:"run_id"`
	Branch       string   `json:"branch"`
	Workflow     string   `json:"workflow"`
	FailedOnly   bool     `json:"failed_only"`
	Timeout      int      `json:"timeout"`
	Local        *bool    `json:"local"`
	Remote       *bool    `json:"remote"`
}

// NeedsConfirmation keeps read-only actions approval-free.
func (t *GitHubOpsTool) NeedsConfirmation(raw json.RawMessage) bool {
	in, err := decodeArgs[githubOpsArgs](raw)
	if err != nil {
		return true
	}
	switch strings.TrimSpace(in.Action) {
	case "pr_status", "pr_list", "pr_comments", "runs_list", "run_view", "run_wait":
		return false
	default:
		return true
	}
}

// RequiresExplicitApproval keeps merge, rerun, and comment behind a fresh
// confirmation even when the user has allowed every tool.
func (t *GitHubOpsTool) RequiresExplicitApproval(raw json.RawMessage) bool {
	in, err := decodeArgs[githubOpsArgs](raw)
	if err != nil {
		return true
	}
	switch strings.TrimSpace(in.Action) {
	case "branch_cleanup", "branch_cleanup_all":
		return true // deleting a branch is always a fresh decision
	case "pr_merge", "run_rerun", "pr_comment":
		return t.opts.RequireConfirmMerge
	default:
		return false
	}
}

// gitHubHandler runs one github_ops action.
type gitHubHandler func(ctx context.Context, in githubOpsArgs) (Result, error)

func (t *GitHubOpsTool) handlers() map[string]gitHubHandler {
	return map[string]gitHubHandler{
		"pr_status":   t.prStatus,
		"pr_list":     t.prList,
		"pr_create":   t.prCreate,
		"pr_comments": t.prComments,
		"pr_comment":  t.prComment,
		"pr_ready":    t.prReady,
		"pr_merge":    t.prMerge,

		"branch_cleanup":     t.branchCleanup,
		"branch_cleanup_all": t.branchCleanupAll,
		"runs_list":          t.runsList,
		"run_view":           t.runView,
		"run_rerun":          t.runRerun,
		"run_wait":           t.runWait,
	}
}

// Run dispatches a github_ops action.
func (t *GitHubOpsTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	in, err := decodeArgs[githubOpsArgs](raw)
	if err != nil {
		return Result{}, err
	}
	in.Action = strings.TrimSpace(in.Action)
	if in.Action == "" {
		return Result{Error: "action is required"}, nil
	}
	handler, ok := t.handlers()[in.Action]
	if !ok {
		return Result{Error: fmt.Sprintf("unknown action %q", in.Action)}, nil
	}
	return handler(ctx, in)
}
