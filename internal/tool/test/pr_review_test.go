package tool_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/tool"
)

type reviewFixture struct {
	root, dir, head string
	svc             *tool.Service
}

var reviewKey = "AKIA" + strings.Repeat("Z", 16)

// newReviewFixture publishes refs/pull/5/head on a bare origin and puts a fake
// gh on PATH.
func newReviewFixture(t *testing.T) reviewFixture {
	t.Helper()
	script, err := os.ReadFile(filepath.Join("testdata", "gh_review"))
	require.NoError(t, err)
	root, svc := setup(t)
	remote, dir := t.TempDir(), t.TempDir()
	git(t, remote, "init", "--bare")
	git(t, root, "remote", "add", "origin", remote)

	git(t, root, "switch", "-c", "feat/login")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "auth"), 0o755))
	code := "package auth\n\nfunc ok(p string) bool {\n\tkey := \"" + reviewKey + "\"\n\treturn p == key\n}\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "auth/login.go"), []byte(code), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "go.sum"), []byte("x v1 h1:y\n"), 0o644))
	git(t, root, "add", "auth/login.go", "go.sum")
	git(t, root, "commit", "-m", "login")
	head := strings.TrimSpace(git(t, root, "rev-parse", "HEAD"))
	git(t, root, "push", "origin", "HEAD:refs/pull/5/head")
	diff := git(t, root, "diff", "HEAD~1", "HEAD")
	git(t, root, "switch", "-")

	require.NoError(t, os.WriteFile(filepath.Join(dir, "diff"), []byte(diff), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), script, 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("FAKE_HEAD", head)
	return reviewFixture{root: root, dir: dir, head: head, svc: svc}
}

func (f reviewFixture) run(t *testing.T, message, args string) tool.Result {
	t.Helper()
	ctx := tool.WithUserMessage(context.Background(), message)
	result, err := f.svc.Execute(ctx, "pr_review", json.RawMessage(args))
	require.NoError(t, err)
	return result
}

func (f reviewFixture) posted() string {
	data, _ := os.ReadFile(filepath.Join(f.dir, "posted"))
	return string(data)
}

const goodDraft = `{"action":"draft","summary":"Looks close.","comments":[
 {"path":"auth/login.go","line":5,"start_line":4,"body":"Compare in constant time.","severity":"blocker"},
 {"path":"auth/login.go","line":5,"body":"Name it better.","severity":"nit"}]}`

func TestPRReviewPrepare(t *testing.T) {
	f := newReviewFixture(t)
	before := git(t, f.root, "status", "--porcelain", "--branch")
	result := f.run(t, "", `{"action":"prepare"}`)
	require.Empty(t, result.Error)
	for _, want := range []string{
		"PR #5 by octocat · main ← feat/login", "Risk: high", "Closes: #2", "CI check failed: test",
		"go.sum (lockfile)", "== auth/login.go", "R5     + \treturn p == key", "[REDACTED]",
		"code changed without a matching test change", "looks like a secret",
	} {
		assert.Contains(t, result.Content, want)
	}
	assert.NotContains(t, result.Content, reviewKey)
	assert.Equal(t, before, git(t, f.root, "status", "--porcelain", "--branch"), "no checkout")
	t.Log(result.Content)
}

func TestPRReviewDraftAndSubmit(t *testing.T) {
	f := newReviewFixture(t)
	assert.Contains(t, f.run(t, "", goodDraft).Error, "prepare")
	require.Empty(t, f.run(t, "", `{"action":"prepare","number":5}`).Error)

	bad := f.run(t, "", `{"action":"draft","summary":"s","comments":[{"path":"auth/login.go","line":99,"body":"x","severity":"nit"},{"path":"README.md","line":1,"body":"x","severity":"nit"}]}`)
	assert.Contains(t, bad.Error, "comments[0] auth/login.go:99")
	assert.Contains(t, bad.Error, "comments[1] README.md:1")

	draft := f.run(t, "", goodDraft)
	require.Empty(t, draft.Error)
	assert.Contains(t, draft.Content, "Draft rev-1 · PR #5 · COMMENT · 1 blocker")

	submit := `{"action":"submit","draft_id":"rev-1"}`
	reviewer, ok := f.svc.Get("pr_review")
	require.True(t, ok)
	assert.True(t, tool.RequiresExplicitApproval(reviewer, json.RawMessage(submit)), "asks even in allow all")
	assert.False(t, tool.NeedsConfirmation(reviewer, json.RawMessage(goodDraft)))
	assert.Empty(t, f.posted(), "nothing is posted before submit")

	previewer, ok := tool.PreviewerOf(reviewer)
	require.True(t, ok)
	preview, err := previewer.Preview(context.Background(), json.RawMessage(submit))
	require.NoError(t, err)
	require.Len(t, preview.Review.Items, 1)
	assert.Len(t, preview.Review.Items[0].Snippet, 4)

	card, ok := tool.ReviewerOf(reviewer)
	require.True(t, ok)
	require.NoError(t, card.Revise(json.RawMessage(submit), "shorter"))
	assert.Contains(t, f.run(t, "", submit).Error, "shorter")
	assert.Empty(t, f.posted())

	require.Empty(t, f.run(t, "", submit).Error)
	golden, err := os.ReadFile("testdata/review_request.golden")
	require.NoError(t, err)
	assert.JSONEq(t, strings.Replace(string(golden), "HEAD_SHA", f.head, 1), f.posted())
	assert.Contains(t, f.run(t, "", submit).Error, "unknown draft_id", "no double posting")
}

func TestPRReviewApproveNeedsTheUser(t *testing.T) {
	f := newReviewFixture(t)
	require.Empty(t, f.run(t, "", `{"action":"prepare"}`).Error)
	approve := `{"action":"draft","summary":"ok","event":"APPROVE","comments":[]}`
	for _, message := range []string{"review PR 5", "review it but do not approve", "jangan di-approve dulu"} {
		assert.Contains(t, f.run(t, message, approve).Error, "explicit request", message)
	}
	require.Empty(t, f.run(t, "", goodDraft).Error)
	submit := `{"action":"submit","draft_id":"rev-1","event":"APPROVE"}`
	assert.Contains(t, f.run(t, "submit it", submit).Error, "explicit request")
	assert.Empty(t, f.posted())

	require.NoError(t, os.WriteFile(filepath.Join(f.dir, "own"), nil, 0o600))
	assert.Contains(t, f.run(t, "please approve it", submit).Error, "your own pull request")

	// Switching the event on the card is the user asking.
	require.NoError(t, os.Remove(filepath.Join(f.dir, "own")))
	reviewer, _ := f.svc.Get("pr_review")
	card, _ := tool.ReviewerOf(reviewer)
	require.NoError(t, card.NextEvent(json.RawMessage(`{"draft_id":"rev-1"}`)))
	require.NoError(t, card.NextEvent(json.RawMessage(`{"draft_id":"rev-1"}`)))
	require.Empty(t, f.run(t, "", `{"action":"submit","draft_id":"rev-1"}`).Error)
	assert.Contains(t, f.posted(), `"event":"APPROVE"`)
}
