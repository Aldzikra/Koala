// security.go defines the security_check tool.
package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/gitsec"
	"github.com/aldzikra/koala/pkg/llm"
)

// SecurityTool audits the repository for leaked or leakable secrets.
type SecurityTool struct {
	spec
	root    string
	repoSvc *repository.Service
	client  *git.Client
	allow   []string
}

// NewSecurityCheck creates the security_check tool.
func NewSecurityCheck(root string, repoSvc *repository.Service, client *git.Client, allow []string) *SecurityTool {
	return &SecurityTool{
		spec: spec{
			name:        "security_check",
			description: "Check the repository for secrets: scan reports findings (secrets are redacted), fix_gitignore adds missing .gitignore entries, untrack stops tracking secret files without deleting them (writes require confirmation)",
			confirm:     true,
			schema: &llm.Schema{
				Type: llm.SchemaObject,
				Properties: map[string]*llm.Schema{
					"action":        {Type: llm.SchemaString, Enum: []string{"scan", "fix_gitignore", "untrack"}},
					"history":       {Type: llm.SchemaBoolean, Description: "Also scan commit history (scan)"},
					"history_limit": {Type: llm.SchemaInteger, Description: "Newest commits to scan (default 500)"},
					"paths":         {Type: llm.SchemaArray, Items: &llm.Schema{Type: llm.SchemaString}, Description: "Tracked secret files to untrack (default: all of them)"},
				},
				Required: []string{"action"},
			},
		},
		root: root, repoSvc: repoSvc, client: client, allow: allow,
	}
}

type securityArgs struct {
	Action       string   `json:"action"`
	History      bool     `json:"history"`
	HistoryLimit int      `json:"history_limit"`
	Paths        []string `json:"paths"`
}

// NeedsConfirmation keeps the scan approval-free.
func (t *SecurityTool) NeedsConfirmation(raw json.RawMessage) bool {
	in, err := decodeArgs[securityArgs](raw)
	return err != nil || strings.TrimSpace(in.Action) != "scan"
}

// Run dispatches a security_check action.
func (t *SecurityTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	in, err := decodeArgs[securityArgs](raw)
	if err != nil {
		return Result{}, err
	}
	handlers := map[string]func(context.Context, securityArgs) (string, error){
		"scan":          t.scan,
		"fix_gitignore": t.fixGitignore,
		"untrack":       t.untrack,
	}
	handler, ok := handlers[strings.TrimSpace(in.Action)]
	if !ok {
		return Result{Error: fmt.Sprintf("unknown action %q (use scan, fix_gitignore, or untrack)", in.Action)}, nil
	}
	out, err := handler(ctx, in)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return truncated(out), nil
}

func (t *SecurityTool) options(history bool, limit int) gitsec.Options {
	return gitsec.Options{History: history, HistoryLimit: limit, AllowPaths: t.allow}
}

func (t *SecurityTool) scan(ctx context.Context, in securityArgs) (string, error) {
	findings, err := SecurityAudit(ctx, t.root, t.repoSvc, t.options(in.History, in.HistoryLimit))
	if err != nil {
		return "", err
	}
	return FormatFindings(findings), nil
}

func (t *SecurityTool) readIgnore(ctx context.Context) (string, error) {
	file, err := t.repoSvc.ReadFile(ctx, t.root, ".gitignore")
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if file.Truncated {
		return "", errors.New(".gitignore is too large to edit safely")
	}
	return file.Content, nil
}

// ignorePreview returns .gitignore before and after fix_gitignore.
func (t *SecurityTool) ignorePreview(ctx context.Context) (string, string, error) {
	opts := t.options(false, 0)
	opts.Stacks = projectStacks(ctx, t.root, t.repoSvc, t.client)
	lines, err := gitsec.IgnorePlan(ctx, t.client, opts)
	if err != nil {
		return "", "", err
	}
	before, err := t.readIgnore(ctx)
	if err != nil {
		return "", "", err
	}
	return before, gitsec.AppendIgnores(before, lines), nil
}

func (t *SecurityTool) fixGitignore(ctx context.Context, _ securityArgs) (string, error) {
	before, after, err := t.ignorePreview(ctx)
	if err != nil {
		return "", err
	}
	if before == after {
		return ".gitignore already covers every expected entry", nil
	}
	if _, err := t.repoSvc.WriteFile(ctx, t.root, ".gitignore", after); err != nil {
		return "", err
	}
	return "updated .gitignore\n" + renderWorkflowDiff(".gitignore", before, after), nil
}

// untrackTargets validates the requested paths against what the audit actually
// reports, so untrack cannot be used on ordinary files.
func (t *SecurityTool) untrackTargets(ctx context.Context, requested []string) ([]string, error) {
	findings, err := SecurityAudit(ctx, t.root, t.repoSvc, t.options(false, 0))
	if err != nil {
		return nil, err
	}
	var tracked []string
	for _, f := range findings {
		if f.Kind == gitsec.TrackedSecretFile && f.Severity != gitsec.Info && !slices.Contains(tracked, f.Path) {
			tracked = append(tracked, f.Path)
		}
	}
	for _, path := range requested {
		if !slices.Contains(tracked, path) {
			return nil, fmt.Errorf("%s is not a tracked secret file", path)
		}
	}
	if len(requested) > 0 {
		return requested, nil
	}
	return tracked, nil
}

// untrackPlan returns the paths to untrack and .gitignore before and after.
func (t *SecurityTool) untrackPlan(ctx context.Context, requested []string) ([]string, string, string, error) {
	paths, err := t.untrackTargets(ctx, requested)
	if err != nil || len(paths) == 0 {
		return nil, "", "", err
	}
	ignored, err := t.client.IgnoredPaths(ctx, paths)
	if err != nil {
		return nil, "", "", err
	}
	var lines []string
	for _, path := range paths {
		if !ignored[path] {
			lines = append(lines, "/"+path)
		}
	}
	before, err := t.readIgnore(ctx)
	if err != nil {
		return nil, "", "", err
	}
	return paths, before, gitsec.AppendIgnores(before, lines), nil
}

func (t *SecurityTool) untrack(ctx context.Context, in securityArgs) (string, error) {
	paths, before, after, err := t.untrackPlan(ctx, in.Paths)
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "no tracked secret files", nil
	}
	var pushed []string
	for _, path := range paths {
		if t.client.OnRemote(ctx, path) {
			pushed = append(pushed, path)
		}
	}
	if err := t.client.RemoveCached(ctx, paths); err != nil {
		return "", err
	}
	if before != after {
		if _, err := t.repoSvc.WriteFile(ctx, t.root, ".gitignore", after); err != nil {
			return "", err
		}
	}
	out := "untracked (files kept on disk): " + strings.Join(paths, ", ") +
		"\ncommit the removal and .gitignore to finish\n"
	if len(pushed) > 0 {
		out += manualSteps(pushed)
	}
	return out, nil
}

// Preview shows the .gitignore diff and the files that stop being tracked.
func (t *SecurityTool) Preview(ctx context.Context, raw json.RawMessage) (Preview, error) {
	in, err := decodeArgs[securityArgs](raw)
	if err != nil {
		return Preview{}, err
	}
	preview := Preview{Path: ".gitignore"}
	switch strings.TrimSpace(in.Action) {
	case "fix_gitignore":
		preview.Before, preview.After, err = t.ignorePreview(ctx)
	case "untrack":
		var paths []string
		paths, preview.Before, preview.After, err = t.untrackPlan(ctx, in.Paths)
		for _, path := range paths {
			preview.Notes = append(preview.Notes, "git rm --cached "+path+" (the file stays on disk)")
		}
	}
	return preview, err
}
