// conflict_resolve.go defines the conflict_resolve tool: schema, policy, and
// dispatch.
package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/aldzikra/koala/internal/codeinspect"
	"github.com/aldzikra/koala/internal/conflict"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
)

const conflictTool = "conflict_resolve"

// conflictReads never change anything; every other action asks.
var conflictReads = map[string]bool{"status": true, "context": true, "propose": true}

// ConflictResolveTool helps finish a merge, rebase, cherry-pick or revert.
type ConflictResolveTool struct {
	spec
	root   string
	client *git.Client
	runner *changeRunner
	checks *RunChecksTool
	limits codeinspect.Limits
	allow  []string

	mu        sync.Mutex
	proposals map[string]*proposal
	seq       int
}

// NewConflictResolve creates the conflict tool.
func NewConflictResolve(root string, repoSvc *repository.Service, store *ChangeStore, checks *RunChecksTool, limits codeinspect.Limits, allow []string) *ConflictResolveTool {
	return &ConflictResolveTool{
		spec: spec{
			name:        conflictTool,
			description: "Resolve merge, rebase, cherry-pick and revert conflicts: status, context and propose read; apply, auto, choose, continue and abort ask the user first",
			confirm:     true,
			schema:      conflictSchema(),
		},
		root: root, client: git.New(root), runner: newChangeRunner(root, repoSvc, store),
		checks: checks, limits: limits, allow: allow, proposals: map[string]*proposal{},
	}
}

func conflictSchema() *llm.Schema {
	str := func(desc string) *llm.Schema { return &llm.Schema{Type: llm.SchemaString, Description: desc} }
	enum := func(desc string, values ...string) *llm.Schema {
		return &llm.Schema{Type: llm.SchemaString, Description: desc, Enum: values}
	}
	resolution := &llm.Schema{
		Type: llm.SchemaObject,
		Properties: map[string]*llm.Schema{
			"block":     {Type: llm.SchemaInteger, Description: "Block number from context"},
			"strategy":  enum("How to resolve it", conflict.Ours, conflict.Theirs, conflict.BothOursFirst, conflict.BothTheirFirst, conflict.Custom),
			"lines":     {Type: llm.SchemaArray, Items: str("One line"), Description: "Replacement lines for custom"},
			"rationale": str("Why, including anything dropped from a side"),
		},
		Required: []string{"block", "strategy", "rationale"},
	}
	return &llm.Schema{
		Type: llm.SchemaObject,
		Properties: map[string]*llm.Schema{
			"action":       enum("What to do", "status", "context", "propose", "apply", "auto", "choose", "continue", "abort"),
			"path":         str("Conflicted file (context, propose, choose)"),
			"resolutions":  {Type: llm.SchemaArray, Items: resolution, Description: "One per block (propose)"},
			"proposal_ids": {Type: llm.SchemaArray, Items: str("Proposal id"), Description: "Proposals to write (apply)"},
			"side":         enum("Whole-file choice (choose)", "ours", "theirs", "delete"),
		},
		Required: []string{"action"},
	}
}

type conflictArgs struct {
	Action      string                `json:"action"`
	Path        string                `json:"path"`
	Resolutions []conflict.Resolution `json:"resolutions"`
	ProposalIDs []string              `json:"proposal_ids"`
	Side        string                `json:"side"`
}

func conflictAction(raw json.RawMessage) string {
	return strings.TrimSpace(decodeArgsLenient[conflictArgs](raw).Action)
}

// NeedsConfirmation keeps the read actions approval-free.
func (t *ConflictResolveTool) NeedsConfirmation(raw json.RawMessage) bool {
	return !conflictReads[conflictAction(raw)]
}

// RequiresExplicitApproval means no mode writes a conflicted file unasked.
func (t *ConflictResolveTool) RequiresExplicitApproval(raw json.RawMessage) bool {
	return t.NeedsConfirmation(raw)
}

// Run dispatches a conflict_resolve action.
func (t *ConflictResolveTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	in, err := decodeArgs[conflictArgs](raw)
	if err != nil {
		return Result{}, err
	}
	handlers := map[string]func(context.Context, conflictArgs) (string, error){
		"status": t.status, "context": t.context, "propose": t.propose,
		"apply": t.apply, "auto": t.auto, "choose": t.choose,
		"continue": t.proceed, "abort": t.abort,
	}
	handler, ok := handlers[strings.TrimSpace(in.Action)]
	if !ok {
		return Result{Error: fmt.Sprintf("unknown action %q", in.Action)}, nil
	}
	out, err := handler(ctx, in)
	if err != nil {
		return Result{Error: git.MaskSecrets(err.Error())}, nil
	}
	return truncated(out), nil
}

// journalScope tells the undo journal which files this call will write.
func (t *ConflictResolveTool) journalScope(raw json.RawMessage) journalScope {
	in := decodeArgsLenient[conflictArgs](raw)
	scope := journalScope{action: strings.TrimSpace(in.Action), index: true}
	switch scope.action {
	case "apply":
		t.mu.Lock()
		defer t.mu.Unlock()
		for _, id := range in.ProposalIDs {
			if p, ok := t.proposals[id]; ok {
				scope.files = append(scope.files, p.file.Path)
			}
		}
	case "auto":
		scope.files, _ = t.client.ConflictFiles(context.Background())
	case "choose":
		scope.files = []string{in.Path}
	default:
		return journalScope{}
	}
	return scope
}
