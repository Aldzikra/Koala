// gitops.go defines the git_ops tool, its schema, and its action table.
package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/journal"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
)

// GitOpsTool exposes higher-level git workflows: per-hunk staging, conflict
// inspection, branch and stash management, blame context and backups.
type GitOpsTool struct {
	spec
	gitClient *git.Client
	policy    GitOpsPolicy
	journal   *journal.Service
}

// NewGitOps creates the advanced git tool. An optional journal records resets
// with the backup refs their undo needs.
func NewGitOps(gitClient *git.Client, policy GitOpsPolicy, journals ...*journal.Service) *GitOpsTool {
	if policy.ProtectedBranches == nil {
		policy.ProtectedBranches = DefaultGitOpsPolicy().ProtectedBranches
	}
	var svc *journal.Service
	if len(journals) > 0 {
		svc = journals[0]
	}
	return &GitOpsTool{
		spec:      gitOpsSpec(),
		gitClient: gitClient,
		policy:    policy,
		journal:   svc,
	}
}

// gitOpsSpec is the tool declaration, split out to keep the constructor small.
func gitOpsSpec() spec {
	return spec{
		name:        "git_ops",
		description: "Advanced git workflows: inspect diffs and hunks, stage per hunk, manage branches and stashes, resolve conflicts, summarize pull requests, read blame and list backups",
		// RequiresConfirmation is true so plan mode and the HTTP API treat
		// this tool as a writer. Actual prompts use NeedsConfirmation,
		// which allows read-only actions without approval.
		confirm: true,
		schema: &llm.Schema{
			Type: llm.SchemaObject,
			Properties: map[string]*llm.Schema{
				"action": {
					Type: llm.SchemaString,
					Enum: []string{
						"analyze_diff", "hunks", "stage_hunks", "unstage", "split_commits",
						"semantic_commit", "branch", "stash", "conflicts", "pr_summary",
						"blame_context", "backups", "reset",
					},
					Description: "The advanced git workflow to run",
				},
				"staged":       {Type: llm.SchemaBoolean, Description: "Use the index instead of the working tree (analyze_diff, hunks)"},
				"path":         {Type: llm.SchemaString, Description: "Repository-relative file path (hunks, conflicts, blame_context, stage_hunks, unstage)"},
				"hunk_indexes": {Type: llm.SchemaArray, Items: &llm.Schema{Type: llm.SchemaInteger}, Description: "Zero-based hunk indexes to stage or unstage; empty means the whole file"},
				"paths":        {Type: llm.SchemaArray, Items: &llm.Schema{Type: llm.SchemaString}, Description: "Repository-relative paths to stage or unstage entirely"},
				"message":      {Type: llm.SchemaString, Description: "Commit message (semantic_commit)"},
				"sub": {
					Type:        llm.SchemaString,
					Enum:        []string{"list", "create", "switch", "rename", "delete", "show", "push", "apply", "pop", "drop"},
					Description: "Sub-action for branch and stash",
				},
				"name":       {Type: llm.SchemaString, Description: "Branch name, or stash message when pushing a stash"},
				"new_name":   {Type: llm.SchemaString, Description: "New branch name (branch rename)"},
				"ref":        {Type: llm.SchemaString, Description: "Stash reference, for example stash@{0}"},
				"base":       {Type: llm.SchemaString, Description: "Base branch or ref for pr_summary; defaults to the upstream branch, then main, then master"},
				"start_line": {Type: llm.SchemaInteger, Description: "First line for blame_context"},
				"end_line":   {Type: llm.SchemaInteger, Description: "Last line for blame_context (at most 200 lines)"},
				"mode": {
					Type:        llm.SchemaString,
					Enum:        []string{"soft", "mixed", "hard", "keep"},
					Description: "Reset mode (reset)",
				},
				"target": {
					Type:        llm.SchemaString,
					Description: "Ref to reset to; defaults to HEAD (reset)",
				},
				"confirm_text": {
					Type:        llm.SchemaString,
					Description: "Exact branch name required for a hard reset, or for a soft/mixed reset of pushed commits",
				},
			},
			Required: []string{"action"},
		},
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
	Mode        string   `json:"mode"`
	Target      string   `json:"target"`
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
	case "reset":
		return true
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

// RequiresExplicitApproval makes a hard reset ask again even in allow-all
// mode; no mode lets it run unasked.
func (t *GitOpsTool) RequiresExplicitApproval(raw json.RawMessage) bool {
	in, err := decodeArgs[gitOpsArgs](raw)
	if err != nil {
		return true
	}
	return strings.TrimSpace(in.Action) == "reset" &&
		strings.EqualFold(strings.TrimSpace(in.Mode), "hard")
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
		"reset":           t.reset,
	}
}

// Run dispatches a git_ops action.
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
