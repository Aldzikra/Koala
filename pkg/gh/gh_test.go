package gh_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/gh"
)

func fakeGH(t *testing.T, mode string) *gh.Client {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", "gh"))
	require.NoError(t, err)
	dir := t.TempDir()
	bin := filepath.Join(dir, "gh")
	require.NoError(t, os.WriteFile(bin, src, 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_GH_MODE", mode)
	return gh.New(dir)
}

func TestPRViewAndList(t *testing.T) {
	client := fakeGH(t, "ok")
	ctx := context.Background()

	pr, err := client.PRView(ctx, "42")
	require.NoError(t, err)
	assert.Equal(t, 42, pr.Number)
	assert.Equal(t, "OPEN", pr.State)
	assert.Equal(t, "feat/pr-github-actions", pr.HeadRefName)
	assert.Equal(t, "APPROVED", pr.ReviewDecision)
	assert.Equal(t, "octocat", pr.Author)
	require.Len(t, pr.Checks, 2)
	assert.Equal(t, gh.Check{Name: "test", Status: "COMPLETED", Conclusion: "SUCCESS", URL: "https://github.com/acme/demo/runs/1"}, pr.Checks[0])
	assert.Equal(t, "lint", pr.Checks[1].Name)

	list, err := client.PRList(ctx, gh.PRListOptions{Author: "@me", Limit: 5})
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, 42, list[0].Number)

	checks, err := client.PRChecks(ctx, 42)
	require.NoError(t, err)
	assert.Equal(t, []gh.Check{{Name: "test", Status: "SUCCESS", Conclusion: "pass", URL: "https://github.com/acme/demo/runs/1"}}, checks)
}

func TestPRMutations(t *testing.T) {
	client := fakeGH(t, "ok")
	ctx := context.Background()

	pr, err := client.PRCreate(ctx, gh.PRCreateOptions{
		Title: "Add GitHub integration", Body: "body", Head: "feat/x", Base: "main",
		Draft: true, Reviewers: []string{"octocat"}, Labels: []string{"feature"},
	})
	require.NoError(t, err)
	assert.Equal(t, 42, pr.Number)

	require.NoError(t, client.PRComment(ctx, 42, "looks good"))
	require.NoError(t, client.PRReady(ctx, 42))
	require.NoError(t, client.PRMerge(ctx, 42, "squash", true))
	require.NoError(t, client.RunRerun(ctx, 123, true))
	assert.ErrorIs(t, client.PRMerge(ctx, 42, "octopus", false), gh.ErrForbidden)
	assert.ErrorIs(t, client.PRComment(ctx, 42, " "), gh.ErrForbidden)
}

func TestPRCreateIsNonInteractive(t *testing.T) {
	client := fakeGH(t, "promptcreate").WithTimeout(3 * time.Second)
	dir := t.TempDir()
	logPath := filepath.Join(dir, "gh.log")
	bodyPath := filepath.Join(dir, "body.md")
	t.Setenv("FAKE_GH_LOG", logPath)
	t.Setenv("FAKE_GH_BODY", bodyPath)

	pr, err := client.PRCreate(context.Background(), gh.PRCreateOptions{
		Title: "Add GitHub integration", Body: "hello\nworld", Head: "feat/x", Base: "main",
	})
	require.NoError(t, err)
	assert.Equal(t, 42, pr.Number)

	logged, err := os.ReadFile(logPath)
	require.NoError(t, err)
	calls := string(logged)
	assert.Contains(t, calls, "pr list --state open --limit 1")
	assert.Contains(t, calls, "--head feat/x")
	assert.Contains(t, calls, "pr create --repo acme/demo --head acme:feat/x")
	assert.Contains(t, calls, "--base main")
	assert.Contains(t, calls, "--body-file ")
	assert.NotContains(t, calls, "--body hello")

	body, err := os.ReadFile(bodyPath)
	require.NoError(t, err)
	assert.Equal(t, "hello\nworld", string(body))
}

func TestPRCreateReturnsExistingPullRequest(t *testing.T) {
	client := fakeGH(t, "existing")
	dir := t.TempDir()
	logPath := filepath.Join(dir, "gh.log")
	t.Setenv("FAKE_GH_LOG", logPath)

	pr, err := client.PRCreate(context.Background(), gh.PRCreateOptions{
		Title: "Add GitHub integration", Body: "body", Head: "feat/x", Base: "main",
	})
	require.NoError(t, err)
	assert.Equal(t, 7, pr.Number)

	logged, err := os.ReadFile(logPath)
	require.NoError(t, err)
	assert.NotContains(t, string(logged), "pr create", "an open pull request must not be created twice")
}

func TestPRCreateTimeout(t *testing.T) {
	client := fakeGH(t, "slowcreate").WithTimeout(100 * time.Millisecond)
	_, err := client.PRCreate(context.Background(), gh.PRCreateOptions{
		Title: "Add GitHub integration", Body: "body", Head: "feat/x", Base: "main",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestRunsAndFailedLogs(t *testing.T) {
	client := fakeGH(t, "ok")
	ctx := context.Background()

	runs, err := client.RunsList(ctx, gh.RunListOptions{Branch: "feat/x", Workflow: "ci", Limit: 5})
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Equal(t, int64(123), runs[0].ID)
	assert.Equal(t, "CI", runs[0].Name)

	run, err := client.RunView(ctx, 123)
	require.NoError(t, err)
	require.Len(t, run.Jobs, 2)
	assert.Equal(t, "failure", run.Jobs[0].Conclusion)
	require.Len(t, run.Jobs[0].Steps, 1)

	logs, err := client.FailedLog(ctx, 123, 200)
	require.NoError(t, err)
	require.Contains(t, logs, "test")
	require.Contains(t, logs, "lint")
	assert.Contains(t, logs["test"][1], "token [REDACTED]")
}

func TestComments(t *testing.T) {
	client := fakeGH(t, "ok")
	comments, err := client.ReviewComments(context.Background(), 42)
	require.NoError(t, err)
	require.Len(t, comments, 2)
	assert.Equal(t, "review", comments[0].Kind)
	assert.Equal(t, "pkg/gh/pr.go", comments[0].Path)
	assert.Equal(t, 12, comments[0].Line)
	assert.Equal(t, "discussion", comments[1].Kind)
}

func TestWaitRunReturnsTheRun(t *testing.T) {
	client := fakeGH(t, "ok")
	run, err := client.WaitRun(context.Background(), 123, time.Minute)
	require.NoError(t, err)
	assert.Equal(t, int64(123), run.ID)
}

func TestTypedErrorsAndHints(t *testing.T) {
	ctx := context.Background()
	cases := map[string]error{
		"unauth":    gh.ErrNotAuthenticated,
		"noremote":  gh.ErrNoRemote,
		"notgithub": gh.ErrNotGitHub,
		"notfound":  gh.ErrNotFound,
	}
	for mode, want := range cases {
		client := fakeGH(t, mode)
		_, err := client.PRView(ctx, "42")
		require.Error(t, err, mode)
		assert.ErrorIs(t, err, want, mode)
	}

	dir := t.TempDir()
	t.Setenv("PATH", dir)
	_, err := gh.New(dir).PRView(ctx, "42")
	assert.ErrorIs(t, err, gh.ErrNotInstalled)
	assert.Contains(t, err.Error(), "https://cli.github.com")
}
