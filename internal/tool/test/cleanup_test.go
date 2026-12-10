package tool_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/tool"
)

const cleanupGH = `#!/bin/sh
case "$1 $2" in
  "repo view") echo '{"defaultBranchRef":{"name":"main"}}' ;;
  "pr view")
    file="$FAKE_PRS/$(echo "$3" | tr / _)"
    [ -f "$file" ] || { echo "no pull requests found" >&2; exit 1; }
    cat "$file" ;;
  "pr merge") ;;
  *) echo "unexpected gh args: $*" >&2; exit 2 ;;
esac
`

type cleanupRepo struct {
	t      *testing.T
	root   string
	remote string
	prs    string
	svc    *tool.Service
}

func newCleanupRepo(t *testing.T) cleanupRepo {
	t.Helper()
	root, svc := setup(t)
	bin, prs, remote := t.TempDir(), t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, "gh"), []byte(cleanupGH), 0o700))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_PRS", prs)
	git(t, remote, "init", "--bare")
	git(t, root, "remote", "add", "origin", remote)
	git(t, root, "push", "-u", "origin", "main")
	return cleanupRepo{t: t, root: root, remote: remote, prs: prs, svc: svc}
}

// branch pushes a feature branch, squash-merges it into main when merged, and
// records its pull request. It leaves the branch checked out.
func (r cleanupRepo) branch(name, state string) string {
	r.t.Helper()
	git(r.t, r.root, "switch", "-c", name, "main")
	file := strings.ReplaceAll(name, "/", "_")
	writeRepoFile(r.t, r.root, file, name+"\n")
	git(r.t, r.root, "add", "-A")
	git(r.t, r.root, "commit", "-m", "feat: "+name)
	git(r.t, r.root, "push", "-u", "origin", name)
	tip := git(r.t, r.root, "rev-parse", "HEAD")
	if state == "MERGED" {
		git(r.t, r.root, "switch", "main")
		git(r.t, r.root, "merge", "--squash", name)
		git(r.t, r.root, "commit", "-m", "squash "+name)
		git(r.t, r.root, "push", "origin", "main")
		git(r.t, r.root, "switch", name)
	}
	r.pr(name, state, tip)
	return tip
}

func (r cleanupRepo) pr(name, state, tip string) {
	r.t.Helper()
	body := fmt.Sprintf(`{"number":7,"state":%q,"headRefName":%q,"headRefOid":%q,"baseRefName":"main"}`, state, name, tip)
	writeRepoFile(r.t, r.prs, strings.ReplaceAll(name, "/", "_"), body)
}

func TestBranchCleanupSquashMerged(t *testing.T) {
	r := newCleanupRepo(t)
	tip := r.branch("feat/done", "MERGED")

	ops, _ := r.svc.Get("github_ops")
	args := json.RawMessage(`{"action":"branch_cleanup"}`)
	assert.True(t, tool.RequiresExplicitApproval(ops, args))
	previewer, ok := tool.PreviewerOf(ops)
	require.True(t, ok)
	preview, err := previewer.Preview(t.Context(), args)
	require.NoError(t, err)
	assert.Contains(t, preview.Notes[0], "PR #7")
	assert.Contains(t, preview.Notes[0], tip[:7])

	res := run(t, r.svc, "github_ops", string(args))
	require.Empty(t, res.Error)
	assert.Equal(t, "main", git(t, r.root, "branch", "--show-current"))
	assert.NotContains(t, git(t, r.root, "branch", "-a"), "feat/done")
	assert.Empty(t, git(t, r.remote, "branch", "--list", "feat/done"))
	assert.Contains(t, git(t, r.root, "for-each-ref", "refs/koala/backup", "--format=%(objectname)"), tip)
}

func TestBranchCleanupRefusals(t *testing.T) {
	r := newCleanupRepo(t)
	r.branch("feat/open", "OPEN")
	r.branch("feat/closed", "CLOSED")
	tip := r.branch("feat/extra", "MERGED")
	writeRepoFile(t, r.root, "later", "unmerged work\n")
	git(t, r.root, "add", "-A")
	git(t, r.root, "commit", "-m", "feat: after the merge")

	for branch, want := range map[string]string{
		"feat/open":   "is open, not merged",
		"feat/closed": "is closed, not merged",
		"feat/extra":  "did not merge",
		"main":        "protected",
		"feat/none":   "no pull request",
	} {
		res := run(t, r.svc, "github_ops", `{"action":"branch_cleanup","branch":"`+branch+`"}`)
		assert.Contains(t, res.Error, want, branch)
	}
	assert.NotEmpty(t, git(t, r.remote, "branch", "--list", "feat/extra"))
	assert.NotEqual(t, tip, git(t, r.root, "rev-parse", "feat/extra"))
}

func TestBranchCleanupAllContinuesAfterFailure(t *testing.T) {
	r := newCleanupRepo(t)
	r.branch("feat/a-stuck", "MERGED")
	// A remote that rejects the deletion of one branch.
	hook := "#!/bin/sh\n[ \"$1\" = refs/heads/feat/a-stuck ] && exit 1\nexit 0\n"
	require.NoError(t, os.WriteFile(filepath.Join(r.remote, "hooks", "update"), []byte(hook), 0o700))
	r.branch("feat/b-done", "MERGED")
	r.branch("feat/c-open", "OPEN")
	git(t, r.root, "switch", "main")

	res := run(t, r.svc, "github_ops", `{"action":"branch_cleanup_all"}`)
	require.Empty(t, res.Error)
	assert.Contains(t, res.Content, "failed feat/a-stuck")
	left := git(t, r.root, "branch", "--format=%(refname:short)")
	assert.Contains(t, left, "feat/a-stuck")
	assert.NotContains(t, left, "feat/b-done")
	assert.Contains(t, left, "feat/c-open")
}

func TestMergeDeletesBranchThroughCleanup(t *testing.T) {
	r := newCleanupRepo(t)
	tip := r.branch("feat/merge", "MERGED")
	body := fmt.Sprintf(`{"number":7,"state":"MERGED","headRefName":"feat/merge","headRefOid":%q,"baseRefName":"main","reviewDecision":"APPROVED"}`, tip)
	writeRepoFile(t, r.prs, "feat_merge", body)
	writeRepoFile(t, r.prs, "7", body)

	res := run(t, r.svc, "github_ops", `{"action":"pr_merge","number":7,"delete_branch":true}`)
	require.Empty(t, res.Error)
	assert.Contains(t, res.Content, "deleted origin/feat/merge")
	assert.Empty(t, git(t, r.remote, "branch", "--list", "feat/merge"))
}
