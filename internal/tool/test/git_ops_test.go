package tool_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/internal/tool"
)

func writeRepoFile(t *testing.T, root, name, content string) {
	t.Helper()
	dest := filepath.Join(root, filepath.FromSlash(name))
	require.NoError(t, os.MkdirAll(filepath.Dir(dest), 0o750))
	require.NoError(t, os.WriteFile(dest, []byte(content), 0o600))
}

func TestGitOpsNeedsConfirmation(t *testing.T) {
	_, svc := setup(t)
	ops, ok := svc.Get("git_ops")
	require.True(t, ok)
	assert.True(t, ops.RequiresConfirmation())

	for raw, want := range map[string]bool{
		`{"action":"analyze_diff"}`:               false,
		`{"action":"hunks","path":"a.txt"}`:       false,
		`{"action":"split_commits"}`:              false,
		`{"action":"conflicts"}`:                  false,
		`{"action":"pr_summary"}`:                 false,
		`{"action":"blame_context","path":"a"}`:   false,
		`{"action":"backups"}`:                    false,
		`{"action":"backups","sub":"create"}`:     false,
		`{"action":"branch"}`:                     false,
		`{"action":"branch","sub":"list"}`:        false,
		`{"action":"stash"}`:                      false,
		`{"action":"stash","sub":"list"}`:         false,
		`{"action":"stash","sub":"show"}`:         false,
		`{"action":"branch","sub":"show"}`:        true,
		`{"action":"stage_hunks","path":"a.txt"}`: true,
		`{"action":"unstage","path":"a.txt"}`:     true,
		`{"action":"semantic_commit"}`:            true,
		`{"action":"branch","sub":"create"}`:      true,
		`{"action":"branch","sub":"switch"}`:      true,
		`{"action":"branch","sub":"rename"}`:      true,
		`{"action":"branch","sub":"delete"}`:      true,
		`{"action":"stash","sub":"push"}`:         true,
		`{"action":"stash","sub":"apply"}`:        true,
		`{"action":"stash","sub":"pop"}`:          true,
		`{"action":"stash","sub":"drop"}`:         true,
		`not json`:                                true,
		`[]`:                                      true,
	} {
		assert.Equal(t, want, tool.NeedsConfirmation(ops, json.RawMessage(raw)), raw)
	}
}

func TestGitOpsAnalyzeDiffCategoriesRisksAndSecrets(t *testing.T) {
	root, svc := setup(t)

	writeRepoFile(t, root, "internal/api/handler.go", "package api\n\nfunc Handle() {}\n")
	writeRepoFile(t, root, "docs/guide.md", strings.Repeat("documented line\n", 501))
	writeRepoFile(t, root, "go.mod", "module example.com/demo\n\ngo 1.27.4\n\nrequire github.com/gin-gonic/gin v1.10.0\n")
	writeRepoFile(t, root, "migrations/0002_users.sql", "CREATE TABLE users (id int);\n")
	writeRepoFile(t, root, "handler_test.go", "package demo\n")
	writeRepoFile(t, root, ".env.example", "API_URL=http://localhost:8080\n")
	writeRepoFile(t, root, "secret.go", "package demo\n\nconst token = \"sk-abcdefghijklmnopqrstuvwxyz\"\n")
	git(t, root, "add", "-A")

	res := run(t, svc, "git_ops", `{"action":"analyze_diff","staged":true}`)
	require.Empty(t, res.Error)
	for _, want := range []string{
		"[code]", "[docs]", "[config]", "[deps]", "[migration]", "[test]",
		"RISK:large", "RISK:deps", "RISK:migration", "SECRET?",
		"dominant category:",
	} {
		assert.Contains(t, res.Content, want)
	}
}

func TestGitOpsHunksAndStaging(t *testing.T) {
	root, svc := setup(t)
	original := "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\nl\n"
	changed := "A\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\nL\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte(original), 0o600))
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "expand a")
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte(changed), 0o600))

	analyzed := run(t, svc, "git_ops", `{"action":"analyze_diff"}`)
	assert.Contains(t, analyzed.Content, "M  +2 -2  a.txt  [code]")
	assert.Contains(t, analyzed.Content, "dominant category: code")

	hunks := run(t, svc, "git_ops", `{"action":"hunks","path":"a.txt"}`)
	require.Empty(t, hunks.Error)
	assert.Contains(t, hunks.Content, "#0 @@")
	assert.Contains(t, hunks.Content, "#1 @@")

	staged := run(t, svc, "git_ops", `{"action":"stage_hunks","path":"a.txt","hunk_indexes":[1,0]}`)
	require.Empty(t, staged.Error)
	assert.Contains(t, staged.Content, "staged hunk(s) #1, #0 from a.txt")
	assert.Contains(t, staged.Content, "+2 -2")
	diff := run(t, svc, "git_diff", `{"staged":true}`).Content
	assert.Contains(t, diff, "+A")
	assert.Contains(t, diff, "+L")

	unstaged := run(t, svc, "git_ops", `{"action":"unstage","path":"a.txt","hunk_indexes":[0,1]}`)
	require.Empty(t, unstaged.Error)
	assert.Contains(t, unstaged.Content, "unstaged hunk(s) #1, #0")
	assert.Equal(t, "no diff", run(t, svc, "git_diff", `{"staged":true}`).Content)

	require.Empty(t, run(t, svc, "git_ops", `{"action":"stage_hunks","paths":["a.txt"]}`).Error)
	assert.Contains(t, run(t, svc, "git_ops", `{"action":"semantic_commit","message":"feat: A and L"}`).Content, "committed ")
	assert.Contains(t, run(t, svc, "git_log", `{"limit":1}`).Content, "feat: A and L")

	bad := run(t, svc, "git_ops", `{"action":"stage_hunks","path":"a.txt","hunk_indexes":[99]}`)
	assert.Contains(t, bad.Error, "out of range")
	bad = run(t, svc, "git_ops", `{"action":"unstage","path":"a.txt","hunk_indexes":[-1]}`)
	assert.Contains(t, bad.Error, "out of range")
}

func TestGitOpsHunksTruncateLongPatches(t *testing.T) {
	root, svc := setup(t)
	original := strings.Repeat("old line\n", 80)
	changed := strings.Repeat("new line\n", 80)
	writeRepoFile(t, root, "long.txt", original)
	git(t, root, "add", "long.txt")
	git(t, root, "commit", "-m", "long file")
	writeRepoFile(t, root, "long.txt", changed)

	res := run(t, svc, "git_ops", `{"action":"hunks","path":"long.txt"}`)
	require.Empty(t, res.Error)
	assert.Contains(t, res.Content, "… +")
}

func TestGitOpsSplitCommits(t *testing.T) {
	root, svc := setup(t)
	writeRepoFile(t, root, "cmd/app/main.go", "package main\n\nfunc main() {}\n")
	writeRepoFile(t, root, "cmd/app/main_test.go", "package main\n")
	writeRepoFile(t, root, "docs/usage.md", "# Usage\n")
	writeRepoFile(t, root, "migrations/0001_init.sql", "CREATE TABLE t (id int);\n")
	writeRepoFile(t, root, "go.mod", "module example.com/demo\n\ngo 1.27.4\n")
	writeRepoFile(t, root, "config.yaml", "log: info\n")
	git(t, root, "add", "-A")

	res := run(t, svc, "git_ops", `{"action":"split_commits"}`)
	require.Empty(t, res.Error)
	for _, want := range []string{
		"1. ", "feat(", "test(", "docs(", "chore(", "feat(db): add database migration",
		"cmd/app/main.go", "cmd/app/main_test.go", "docs/usage.md",
	} {
		assert.Contains(t, res.Content, want)
	}

	// A code diff mentioning a bug becomes a fix group.
	writeRepoFile(t, root, "internal/code.go", "package internal\n")
	git(t, root, "add", "internal/code.go")
	writeRepoFile(t, root, "internal/code.go", "package internal\n\n// fix a bug here\n")
	git(t, root, "add", "internal/code.go")
	fixPlan := run(t, svc, "git_ops", `{"action":"split_commits"}`)
	assert.Contains(t, fixPlan.Content, "fix(internal):")
}

func TestGitOpsSemanticCommitValidation(t *testing.T) {
	root, svc := setup(t)
	writeRepoFile(t, root, "code.go", "package demo\n\nfunc f() {}\n")
	git(t, root, "add", "code.go")

	for _, message := range []string{
		"update stuff",
		"feat:",
		"feat: ",
		"feat(scope): ",
		"Feat(scope): capital type",
		"feat(SCOPE): upper scope",
		"feat: " + strings.Repeat("x", 73),
	} {
		raw, _ := json.Marshal(map[string]string{"action": "semantic_commit", "message": message})
		res := run(t, svc, "git_ops", string(raw))
		assert.NotEmpty(t, res.Error, message)
	}

	require.Empty(t, run(t, svc, "git_ops", `{"action":"semantic_commit","message":"feat(api): add handler"}`).Error)
	assert.Contains(t, run(t, svc, "git_log", `{"limit":1}`).Content, "feat(api): add handler")
	assert.Contains(t, run(t, svc, "git_ops", `{"action":"semantic_commit","message":"feat: nothing"}`).Error, "nothing staged")
}

func TestGitOpsSemanticCommitRejectsSecrets(t *testing.T) {
	root, svc := setup(t)
	writeRepoFile(t, root, "leak.go", "package demo\n\nconst token = \"sk-abcdefghijklmnopqrstuvwxyz\"\n")
	writeRepoFile(t, root, "safe.go", "package demo\n")
	git(t, root, "add", "-A")

	res := run(t, svc, "git_ops", `{"action":"semantic_commit","message":"feat: add leak"}`)
	assert.Contains(t, res.Error, "secret")
	assert.Contains(t, res.Error, "leak.go")
	assert.NotContains(t, run(t, svc, "git_log", `{"limit":1}`).Content, "add leak")
}

func TestGitOpsBranchWorkflow(t *testing.T) {
	root, svc := setup(t)

	require.Empty(t, run(t, svc, "git_ops", `{"action":"branch","sub":"create","name":"feat/x"}`).Error)
	assert.Contains(t, run(t, svc, "git_ops", `{"action":"branch","sub":"list"}`).Content, "* feat/x")
	require.Empty(t, run(t, svc, "git_ops", `{"action":"branch","sub":"rename","name":"feat/x","new_name":"feat/y"}`).Error)
	require.Empty(t, run(t, svc, "git_ops", `{"action":"branch","sub":"switch","name":"main"}`).Error)
	require.Empty(t, run(t, svc, "git_ops", `{"action":"branch","sub":"delete","name":"feat/y"}`).Error)

	blocked := run(t, svc, "git_ops", `{"action":"branch","sub":"delete","name":"main"}`)
	assert.Contains(t, blocked.Error, "protected")
	blocked = run(t, svc, "git_ops", `{"action":"branch","sub":"rename","name":"main","new_name":"other"}`)
	assert.Contains(t, blocked.Error, "protected")

	// An unmerged branch survives branch -d.
	require.Empty(t, run(t, svc, "git_ops", `{"action":"branch","sub":"create","name":"feat/unmerged"}`).Error)
	writeRepoFile(t, root, "unmerged.txt", "work\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-m", "unmerged work")
	require.Empty(t, run(t, svc, "git_ops", `{"action":"branch","sub":"switch","name":"main"}`).Error)
	refused := run(t, svc, "git_ops", `{"action":"branch","sub":"delete","name":"feat/unmerged"}`)
	assert.Contains(t, refused.Error, "not fully merged")

	// Destructive mode requires the exact branch name and records a backup.
	destructive := tool.NewService(root, mustOps(t, root, tool.GitOpsPolicy{AllowDestructive: true}))
	wrong := run(t, destructive, "git_ops", `{"action":"branch","sub":"delete","name":"feat/unmerged","confirm_text":"nope"}`)
	assert.Contains(t, wrong.Error, "confirm_text")
	assert.Contains(t, run(t, destructive, "git_ops", `{"action":"branch","sub":"list"}`).Content, "feat/unmerged")
	require.Empty(t, run(t, destructive, "git_ops", `{"action":"branch","sub":"delete","name":"feat/unmerged","confirm_text":"feat/unmerged"}`).Error)
	assert.NotContains(t, run(t, destructive, "git_ops", `{"action":"branch","sub":"list"}`).Content, "feat/unmerged")
	assert.Contains(t, run(t, destructive, "git_ops", `{"action":"backups"}`).Content, "refs/koala/backup/")

	protected := tool.NewService(root, mustOps(t, root, tool.GitOpsPolicy{AllowDestructive: true}))
	blocked = run(t, protected, "git_ops", `{"action":"branch","sub":"delete","name":"main","confirm_text":"main"}`)
	assert.Contains(t, blocked.Error, "protected")

	assert.Contains(t, run(t, svc, "git_ops", `{"action":"branch","sub":"push","name":"main"}`).Error, "unknown branch sub-action")
}

func TestGitOpsStashWorkflowAndDropBackup(t *testing.T) {
	root, svc := setup(t)

	writeRepoFile(t, root, "a.txt", "stashed\n")
	require.Empty(t, run(t, svc, "git_ops", `{"action":"stash","sub":"push","name":"wip"}`).Error)
	assert.Contains(t, run(t, svc, "git_ops", `{"action":"stash","sub":"list"}`).Content, "wip")
	assert.Contains(t, run(t, svc, "git_ops", `{"action":"stash","sub":"show"}`).Content, "stashed")
	require.Empty(t, run(t, svc, "git_ops", `{"action":"stash","sub":"pop"}`).Error)

	writeRepoFile(t, root, "a.txt", "apply me\n")
	require.Empty(t, run(t, svc, "git_ops", `{"action":"stash","sub":"push","name":"apply"}`).Error)
	require.Empty(t, run(t, svc, "git_ops", `{"action":"stash","sub":"apply","ref":"stash@{0}"}`).Error)
	require.Empty(t, run(t, svc, "git_ops", `{"action":"stash","sub":"drop","ref":"stash@{0}"}`).Error)

	writeRepoFile(t, root, "a.txt", "drop me\n")
	require.Empty(t, run(t, svc, "git_ops", `{"action":"stash","sub":"push","name":"drop"}`).Error)
	require.Empty(t, run(t, svc, "git_ops", `{"action":"stash","sub":"drop","ref":"stash@{0}"}`).Error)
	assert.Contains(t, run(t, svc, "git_ops", `{"action":"stash","sub":"list"}`).Content, "no stashes")
	backups := run(t, svc, "git_ops", `{"action":"backups"}`)
	assert.Contains(t, backups.Content, "refs/koala/backup/")
	assert.Contains(t, backups.Content, "restore files:  git stash apply")

	assert.Contains(t, run(t, svc, "git_ops", `{"action":"stash","sub":"apply","ref":"nope"}`).Error, "stash apply")
}

func TestGitOpsConflictsRealMerge(t *testing.T) {
	root, svc := setup(t)
	writeRepoFile(t, root, "conflict.txt", "base\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "base")
	git(t, root, "checkout", "-b", "theirs")
	writeRepoFile(t, root, "conflict.txt", "theirs\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "theirs")
	git(t, root, "checkout", "main")
	writeRepoFile(t, root, "conflict.txt", "ours\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "ours")

	cmd := exec.Command("git", "merge", "theirs")
	cmd.Dir = root
	_ = cmd.Run() // conflict is expected

	list := run(t, svc, "git_ops", `{"action":"conflicts"}`)
	require.Empty(t, list.Error)
	assert.Contains(t, list.Content, "conflict.txt (1 conflict block(s))")

	detail := run(t, svc, "git_ops", `{"action":"conflicts","path":"conflict.txt"}`)
	require.Empty(t, detail.Error)
	assert.Contains(t, detail.Content, "=== OURS ===")
	assert.Contains(t, detail.Content, "=== BASE ===")
	assert.Contains(t, detail.Content, "=== THEIRS ===")
	assert.Contains(t, detail.Content, "ours")
	assert.Contains(t, detail.Content, "base")
	assert.Contains(t, detail.Content, "theirs")
	assert.Contains(t, detail.Content, "Propose a resolution to the developer; do not write the file before they agree.")

	// The tool never writes the conflicted file.
	content, err := os.ReadFile(filepath.Join(root, "conflict.txt"))
	require.NoError(t, err)
	assert.Contains(t, string(content), "<<<<<<<")
}

func TestGitOpsPullRequestSummary(t *testing.T) {
	root, svc := setup(t)
	git(t, root, "checkout", "-b", "feature")
	writeRepoFile(t, root, "feature.go", "package demo\n")
	writeRepoFile(t, root, "feature_test.go", "package demo\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-m", "feat: add feature")

	res := run(t, svc, "git_ops", `{"action":"pr_summary","base":"main"}`)
	require.Empty(t, res.Error)
	for _, want := range []string{
		"## Title (suggested)", "feat: add feature", "## Summary",
		"## Changes", "| File | Category | +/- |", "## Risks", "## Testing",
		"feature_test.go",
	} {
		assert.Contains(t, res.Content, want)
	}

	defaultBase := run(t, svc, "git_ops", `{"action":"pr_summary"}`)
	require.Empty(t, defaultBase.Error)
	assert.Contains(t, defaultBase.Content, "feat: add feature")
}

func TestGitOpsBlameContextAndBackups(t *testing.T) {
	root, svc := setup(t)
	lines := make([]string, 250)
	for i := range lines {
		lines[i] = "line"
	}
	writeRepoFile(t, root, "big.txt", strings.Join(lines, "\n")+"\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-m", "add big file")

	res := run(t, svc, "git_ops", `{"action":"blame_context","path":"big.txt","start_line":1,"end_line":300}`)
	require.Empty(t, res.Error)
	assert.Contains(t, res.Content, " | ")
	assert.Contains(t, res.Content, "add big file")
	assert.LessOrEqual(t, strings.Count(strings.TrimSpace(res.Content), "\n")+1, 200)

	backups := run(t, svc, "git_ops", `{"action":"backups"}`)
	assert.Equal(t, "no backups", backups.Content)
}

func TestGitOpsRejectsBadArguments(t *testing.T) {
	root, svc := setup(t)
	for _, raw := range []string{
		`{"action":"hunks"}`,
		`{"action":"hunks","path":"../a.txt"}`,
		`{"action":"stage_hunks","path":"../a.txt","hunk_indexes":[0]}`,
		`{"action":"unstage","path":"../a.txt","hunk_indexes":[0]}`,
		`{"action":"unstage"}`,
		`{"action":"semantic_commit"}`,
		`{"action":"branch","sub":"create"}`,
		`{"action":"branch","sub":"create","name":"-f"}`,
		`{"action":"branch","sub":"delete","name":"a..b"}`,
		`{"action":"branch","sub":"rename","name":"ok","new_name":"-bad"}`,
		`{"action":"stash","sub":"show","ref":"--evil"}`,
		`{"action":"stash","sub":"apply","ref":"-f"}`,
		`{"action":"stash","sub":"pop","ref":"ext::sh"}`,
		`{"action":"stash","sub":"drop","ref":"-f"}`,
		`{"action":"conflicts","path":"../a.txt"}`,
		`{"action":"blame_context","path":"../a.txt"}`,
		`{"action":"pr_summary","base":"--all"}`,
		`{"action":"nope"}`,
	} {
		assert.NotEmpty(t, run(t, svc, "git_ops", raw).Error, raw)
	}
	assert.NotEmpty(t, run(t, svc, "git_ops", `{"action":"hunks","path":"`+root+`/a.txt"}`).Error)

	_, err := svc.Execute(context.Background(), "git_ops", json.RawMessage(`[]`))
	assert.Error(t, err)
}

func mustOps(t *testing.T, root string, policy tool.GitOpsPolicy) tool.Tool {
	t.Helper()
	svc := tool.NewDefaultService(root, repository.NewService(repository.Options{}), policy)
	ops, ok := svc.Get("git_ops")
	require.True(t, ok)
	return ops
}
