package tool_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/internal/tool"
)

// installFakeGH puts the scriptable gh stub first on PATH.
func installFakeGH(t *testing.T, mode string) {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", "gh"))
	require.NoError(t, err)
	dir := t.TempDir()
	bin := filepath.Join(dir, "gh")
	require.NoError(t, os.WriteFile(bin, src, 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_GH_MODE", mode)
}

// setupGitHub adds a fake gh and a bare origin to the standard fixture.
func setupGitHub(t *testing.T, mode string) (string, *tool.Service) {
	t.Helper()
	root, svc := setup(t)
	installFakeGH(t, mode)
	remote := t.TempDir()
	git(t, remote, "init", "--bare")
	git(t, root, "remote", "add", "origin", remote)
	return root, svc
}

func TestGitHubOpsConfirmation(t *testing.T) {
	_, svc := setup(t)
	ops, ok := svc.Get("github_ops")
	require.True(t, ok)
	assert.True(t, ops.RequiresConfirmation())

	for raw, want := range map[string]bool{
		`{"action":"pr_status"}`:   false,
		`{"action":"pr_list"}`:     false,
		`{"action":"pr_comments"}`: false,
		`{"action":"runs_list"}`:   false,
		`{"action":"run_view"}`:    false,
		`{"action":"run_wait"}`:    false,
		`{"action":"pr_create"}`:   true,
		`{"action":"pr_merge"}`:    true,
		`{"action":"run_rerun"}`:   true,
	} {
		assert.Equal(t, want, tool.NeedsConfirmation(ops, json.RawMessage(raw)), raw)
	}

	for raw, want := range map[string]bool{
		`{"action":"pr_merge","number":1}`:   true,
		`{"action":"run_rerun","run_id":1}`:  true,
		`{"action":"pr_comment","number":1}`: true,
		`{"action":"pr_create","title":"x"}`: false,
		`{"action":"pr_status"}`:             false,
	} {
		assert.Equal(t, want, tool.RequiresExplicitApproval(ops, json.RawMessage(raw)), raw)
	}
}

func TestGitHubReadActions(t *testing.T) {
	_, svc := setupGitHub(t, "ok")

	status := run(t, svc, "github_ops", `{"action":"pr_status","number":42}`)
	require.Empty(t, status.Error)
	assert.Contains(t, status.Content, "#42 Add GitHub integration")
	assert.Contains(t, status.Content, "review APPROVED")
	assert.Contains(t, status.Content, "test SUCCESS")

	list := run(t, svc, "github_ops", `{"action":"pr_list","state":"open"}`)
	require.Empty(t, list.Error)
	assert.Contains(t, list.Content, "#42")
	assert.Contains(t, list.Content, "feat/pr-github-actions")

	comments := run(t, svc, "github_ops", `{"action":"pr_comments","number":42}`)
	require.Empty(t, comments.Error)
	assert.Contains(t, comments.Content, "pkg/gh/pr.go:12")
	assert.Contains(t, comments.Content, "LGTM")

	runs := run(t, svc, "github_ops", `{"action":"runs_list","branch":"feat/x"}`)
	require.Empty(t, runs.Error)
	assert.Contains(t, runs.Content, "123")
	assert.Contains(t, runs.Content, "ci")

	view := run(t, svc, "github_ops", `{"action":"run_view","run_id":123}`)
	require.Empty(t, view.Error)
	assert.Contains(t, view.Content, "run 123")
	assert.Contains(t, view.Content, "Run tests")
	assert.Contains(t, view.Content, "failed log test")
	assert.Contains(t, view.Content, "[REDACTED]")
}

func TestGitHubCreate(t *testing.T) {
	_, svc := setupGitHub(t, "ok")
	run(t, svc, "git_switch", `{"branch":"feat/pr-github-actions","create":true}`)

	created := run(t, svc, "github_ops", `{"action":"pr_create","title":"Add GitHub integration"}`)
	require.Empty(t, created.Error)
	assert.Contains(t, created.Content, "opened pull request")
	assert.Contains(t, created.Content, "#42")

	sameBranch := run(t, svc, "github_ops",
		`{"action":"pr_create","title":"x","head":"feat/pr-github-actions","base":"feat/pr-github-actions"}`)
	assert.Contains(t, sameBranch.Error, "head and base are both")

	protected := run(t, svc, "github_ops", `{"action":"pr_create","title":"x","head":"main"}`)
	assert.Contains(t, protected.Error, "protected")
}

// setupGitHubProtectedMain publishes main, then leaves the checkout on it.
func setupGitHubProtectedMain(t *testing.T) (string, *tool.Service) {
	t.Helper()
	root, svc := setup(t)
	remote := t.TempDir()
	git(t, remote, "init", "--bare")
	git(t, root, "remote", "add", "origin", remote)
	git(t, root, "push", "-u", "origin", "main")
	return root, svc
}

func TestPRCreateSuggestsBranchOnProtectedMain(t *testing.T) {
	cases := []struct {
		name    string
		file    string
		message string
		want    string
	}{
		{
			name: "feat", file: "feature.go",
			message: "feat: add branch suggestions for pull requests",
			want:    "feat/add-branch-suggestions-pull-requests",
		},
		{
			name: "fix", file: "config.go",
			message: "fix: nil pointer in config loader",
			want:    "fix/nil-pointer-config-loader",
		},
		{
			name: "docs", file: "docs/refactor.md",
			message: "docs: document refactor and docs tools",
			want:    "docs/document-refactor-docs-tools",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, svc := setupGitHubProtectedMain(t)
			require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, tc.file)), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(root, tc.file), []byte("body\n"), 0o600))
			git(t, root, "add", tc.file)
			git(t, root, "commit", "-m", tc.message)
			require.NoError(t, os.WriteFile(filepath.Join(root, "uncommitted.txt"), []byte("wip\n"), 0o600))

			out := run(t, svc, "github_ops", `{"action":"pr_create","title":"x"}`)
			require.NotEmpty(t, out.Error)
			assert.Contains(t, out.Error, "suggested branch: "+tc.want)
			assert.Contains(t, out.Error, "local commits not pushed to base (1)")
			assert.Contains(t, out.Error, "uncommitted changes: 0 staged")
			assert.Contains(t, out.Error, "git_ops {action: \"branch\"")
			assert.Contains(t, out.Error, "semantic_commit")
			assert.Contains(t, out.Error, "destructive")
			assert.Contains(t, out.Error, "pr_create")
		})
	}
}

func TestGitHubMergeGuards(t *testing.T) {
	_, svc := setupGitHub(t, "ok")
	merged := run(t, svc, "github_ops", `{"action":"pr_merge","number":42}`)
	require.Empty(t, merged.Error)
	assert.Contains(t, merged.Content, "merged #42 with squash")

	_, strict := setupGitHub(t, "unapproved")
	blocked := run(t, strict, "github_ops", `{"action":"pr_merge","number":42}`)
	assert.Contains(t, blocked.Error, "review is not approved")

	half := run(t, strict, "github_ops", `{"action":"pr_merge","number":42,"force_checks":true}`)
	assert.Contains(t, half.Error, "confirm_text=42")

	forced := run(t, strict, "github_ops",
		`{"action":"pr_merge","number":42,"force_checks":true,"confirm_text":"42","delete_branch":true}`)
	require.Empty(t, forced.Error)
	assert.Contains(t, forced.Content, "deleted the remote branch")
}

func TestGitHubRunActions(t *testing.T) {
	_, svc := setupGitHub(t, "ok")

	rerun := run(t, svc, "github_ops", `{"action":"run_rerun","run_id":123,"failed_only":true}`)
	require.Empty(t, rerun.Error)
	assert.Contains(t, rerun.Content, "failed jobs of run 123")

	wait := run(t, svc, "github_ops", `{"action":"run_wait","run_id":123,"timeout":1}`)
	require.Empty(t, wait.Error)
	assert.Contains(t, wait.Content, "run 123")
	assert.Contains(t, wait.Content, "failed log test")

	missing := run(t, svc, "github_ops", `{"action":"run_view"}`)
	assert.Contains(t, missing.Error, "run_id is required")
}

func TestGitHubDisabled(t *testing.T) {
	root, _ := setup(t)
	svc := tool.NewDefaultServiceWithConfig(root, repository.NewService(repository.Options{}), tool.Config{})
	_, ok := svc.Get("github_ops")
	assert.False(t, ok)
}
