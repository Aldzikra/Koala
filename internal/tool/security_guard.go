// security_guard.go blocks tools that would commit, publish, or create an
// exposed secret. It runs inside Run, so no permission mode skips it.
package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/gitsec"
)

// guardRequest says what one tool call must be checked for.
type guardRequest struct {
	audit    bool
	worktree bool
	// replacing are files about to be staged again; their old staged content
	// is no reason to refuse the new one.
	replacing []string
	// creating maps new file paths to their content.
	creating map[string]string
}

type commitGuard struct {
	root    string
	client  *git.Client
	repoSvc *repository.Service
	allow   []string
}

type guardedTool struct {
	Tool
	guard   *commitGuard
	request func(ctx context.Context, raw json.RawMessage) guardRequest
}

// wrap puts the guard in front of every tool that can leak a secret.
func (g *commitGuard) wrap(tools []Tool) []Tool {
	requests := map[string]func(context.Context, json.RawMessage) guardRequest{
		"git_add":       addRequest,
		"git_commit":    commitRequest,
		"git_ops":       gitOpsRequest,
		"github_ops":    githubRequest,
		"write_file":    g.writeRequest,
		"edit_file":     editRequest,
		"apply_changes": changesRequest,
		conflictTool:    conflictRequest,
	}
	for i, t := range tools {
		if request, ok := requests[t.Name()]; ok {
			tools[i] = guardedTool{Tool: t, guard: g, request: request}
		}
	}
	return tools
}

// Unwrap returns the guarded tool.
func (t guardedTool) Unwrap() Tool { return t.Tool }

// NeedsConfirmation forwards the wrapped tool's policy.
func (t guardedTool) NeedsConfirmation(raw json.RawMessage) bool {
	return NeedsConfirmation(t.Tool, raw)
}

// RequiresExplicitApproval forwards the wrapped tool's policy.
func (t guardedTool) RequiresExplicitApproval(raw json.RawMessage) bool {
	return RequiresExplicitApproval(t.Tool, raw)
}

// Run refuses the call when the guard finds a critical problem.
func (t guardedTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	blocked, note := t.guard.check(ctx, t.request(ctx, raw))
	if blocked != "" {
		return Result{Error: blocked}, nil
	}
	result, err := t.Tool.Run(ctx, raw)
	if note != "" && result.Error == "" {
		result.Content += "\n" + note
	}
	return result, err
}

// check returns why the call is blocked, or a note about allowed paths.
func (g *commitGuard) check(ctx context.Context, req guardRequest) (string, string) {
	findings := g.created(ctx, req.creating)
	if req.audit {
		if _, err := g.client.GitPath(ctx, "config"); err != nil {
			return "", "" // not a repository: git itself will refuse
		}
		audited, err := gitsec.Audit(ctx, g.client, gitsec.Options{
			Scope: gitsec.ScopeGuard, Worktree: req.worktree, AllowPaths: g.allow,
		})
		if err != nil {
			return "blocked: the security check could not run: " + err.Error(), ""
		}
		findings = append(findings, audited...)
	}
	var blocked, allowed []string
	for _, f := range findings {
		switch {
		case f.Severity == gitsec.Info:
			allowed = append(allowed, f.Path)
		case f.Kind == gitsec.SecretInStaged && slices.Contains(req.replacing, f.Path):
		default:
			blocked = append(blocked, fmt.Sprintf("- %s: %s", f.Location(), f.Detail))
		}
	}
	if len(blocked) > 0 {
		return "blocked by the security guard (allow-all mode does not skip it):\n" +
			strings.Join(blocked, "\n") +
			"\nRun security_check fix_gitignore or security_check untrack. A file tracked on purpose goes in security.allow_paths.", ""
	}
	if len(allowed) > 0 {
		return "", "allowed by security.allow_paths: " + strings.Join(slices.Compact(allowed), ", ")
	}
	return "", ""
}

// created reports new secret files that git would not ignore.
func (g *commitGuard) created(ctx context.Context, files map[string]string) []gitsec.Finding {
	var findings []gitsec.Finding
	for path, content := range files {
		read := func(string) (string, bool) { return content, true }
		if !gitsec.IsSensitive(path, read) {
			continue
		}
		ignored, err := g.client.IgnoredPaths(ctx, []string{path})
		if err != nil || ignored[path] {
			continue
		}
		severity := gitsec.Critical
		if gitsec.Allowed(path, g.allow) {
			severity = gitsec.Info
		}
		findings = append(findings, gitsec.Finding{
			Kind: gitsec.UnignoredSecretFile, Severity: severity, Path: path,
			Detail: "would create a secret file that is not ignored",
		})
	}
	return findings
}

func addRequest(_ context.Context, raw json.RawMessage) guardRequest {
	in := decodeArgsLenient[struct {
		Paths []string `json:"paths"`
	}](raw)
	return guardRequest{audit: true, replacing: in.Paths}
}

// conflictRequest audits what continue is about to commit.
func conflictRequest(_ context.Context, raw json.RawMessage) guardRequest {
	return guardRequest{audit: conflictAction(raw) == "continue"}
}

func commitRequest(_ context.Context, raw json.RawMessage) guardRequest {
	in := decodeArgsLenient[struct {
		All bool `json:"all"`
	}](raw)
	return guardRequest{audit: true, worktree: in.All}
}

func gitOpsRequest(_ context.Context, raw json.RawMessage) guardRequest {
	in := decodeArgsLenient[gitOpsArgs](raw)
	switch strings.TrimSpace(in.Action) {
	case "stage_hunks":
		return guardRequest{audit: true, replacing: append(in.Paths, in.Path)}
	case "semantic_commit":
		return guardRequest{audit: true}
	}
	return guardRequest{}
}

func githubRequest(_ context.Context, raw json.RawMessage) guardRequest {
	in := decodeArgsLenient[githubOpsArgs](raw)
	return guardRequest{audit: strings.TrimSpace(in.Action) == "pr_create"}
}

func (g *commitGuard) writeRequest(ctx context.Context, raw json.RawMessage) guardRequest {
	in := decodeArgsLenient[struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}](raw)
	if _, err := g.repoSvc.ReadFile(ctx, g.root, in.Path); err == nil {
		return guardRequest{} // overwriting an existing file creates nothing
	}
	return guardRequest{creating: map[string]string{in.Path: in.Content}}
}

func editRequest(_ context.Context, raw json.RawMessage) guardRequest {
	in := decodeArgsLenient[editFileArgs](raw)
	if !in.Create {
		return guardRequest{}
	}
	return guardRequest{creating: map[string]string{in.Path: in.Content}}
}

func changesRequest(_ context.Context, raw json.RawMessage) guardRequest {
	in := decodeArgsLenient[applyChangesArgs](raw)
	creating := make(map[string]string)
	for _, change := range in.Changes {
		switch strings.ToLower(strings.TrimSpace(change.Op)) {
		case "create":
			creating[change.Path] = change.Content
		case "rename":
			creating[change.To] = ""
		}
	}
	return guardRequest{creating: creating}
}
