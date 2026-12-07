// gitops.go defines the git_ops tool, its schema, and its action table.
package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/git"
)

// GitOpsTool exposes higher-level git workflows: per-hunk staging, conflict
// inspection, branch and stash management, blame context and backups.
type GitOpsTool struct {
	spec
	gitClient *git.Client
	policy    GitOpsPolicy
}

// NewGitOps creates the advanced git tool.
func NewGitOps(gitClient *git.Client, policy GitOpsPolicy) *GitOpsTool {
	if policy.ProtectedBranches == nil {
		policy.ProtectedBranches = DefaultGitOpsPolicy().ProtectedBranches
	}
	return &GitOpsTool{
		spec: spec{
			name:        "git_ops",
			description: "Advanced git workflows: inspect diffs and hunks, stage per hunk, manage branches and stashes, resolve conflicts, summarize pull requests, read blame and list backups",
			// RequiresConfirmation is true so plan mode and the HTTP API treat
			// this tool as a writer. Actual prompts use NeedsConfirmation,
			// which allows read-only actions without approval.
			confirm: true,
			schema: &gemini.Schema{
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
			},
		},
		gitClient: gitClient,
		policy:    policy,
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
	in, err := decodeArgs[gitOpsArgs](raw)
	if err != nil {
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

// gitOpsHandler runs one git_ops action.
type gitOpsHandler func(ctx context.Context, in gitOpsArgs) (Result, error)

func (t *GitOpsTool) handlers() map[string]gitOpsHandler {
	return map[string]gitOpsHandler{
		"analyze_diff":    t.analyzeDiff,
		"hunks":           t.hunks,
		"stage_hunks":     t.stageHunks,
		"unstage":         t.unstage,
		"split_commits":   t.splitCommits,
		"semantic_commit": t.semanticCommit,
		"branch":          t.branch,
		"stash":           t.stash,
		"conflicts":       t.conflicts,
		"pr_summary":      t.prSummary,
		"blame_context":   t.blameContext,
		"backups":         t.backups,
	}
}

func (t *GitOpsTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	in, err := decodeArgs[gitOpsArgs](raw)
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
