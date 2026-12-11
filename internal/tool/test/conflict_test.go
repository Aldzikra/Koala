package tool_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/tool"
)

// commitFiles writes and commits files; an empty body deletes the file.
func commitFiles(t *testing.T, root, message string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		if body == "" {
			git(t, root, "rm", "-q", name)
			continue
		}
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0o600))
		git(t, root, "add", name)
	}
	git(t, root, "commit", "-qm", message)
}

// conflicting runs a git command that is expected to stop on a conflict.
func conflicting(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.Error(t, err, string(out))
}

// diverged builds main and side, each changing the same files differently.
func diverged(t *testing.T, base, ours, theirs map[string]string, cfg tool.Config) (string, *tool.Service) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root, svc := setupWithConfig(t, cfg)
	commitFiles(t, root, "base", base)
	git(t, root, "switch", "-qc", "side")
	commitFiles(t, root, "their change", theirs)
	git(t, root, "switch", "-q", "main")
	commitFiles(t, root, "our change", ours)
	return root, svc
}

func text(middle string) map[string]string {
	return map[string]string{"f.txt": "one\n" + middle + "\nthree\n"}
}

func resolveBoth(t *testing.T, svc *tool.Service) {
	t.Helper()
	proposed := run(t, svc, "conflict_resolve",
		`{"action":"propose","path":"f.txt","resolutions":[{"block":0,"strategy":"both_ours_first","rationale":"independent"}]}`)
	require.Empty(t, proposed.Error)
	id := regexpID(t, proposed.Content)
	applied := run(t, svc, "conflict_resolve", `{"action":"apply","proposal_ids":["`+id+`"]}`)
	require.Empty(t, applied.Error)
}

func TestConflictMergeFlowAndUndo(t *testing.T) {
	r := setupUndo(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	commitFiles(t, r.root, "base", text("two"))
	git(t, r.root, "switch", "-qc", "side")
	commitFiles(t, r.root, "their change", text("theirs"))
	git(t, r.root, "switch", "-q", "main")
	commitFiles(t, r.root, "our change", text("ours"))
	conflicting(t, r.root, "merge", "side")

	status := r.ok("conflict_resolve", `{"action":"status"}`)
	assert.Contains(t, status, "ours = main (current) · theirs = side (incoming)")
	assert.Contains(t, status, "f.txt · content · 1 blocks · 0 auto-resolvable")
	details := r.ok("conflict_resolve", `{"action":"context","path":"f.txt"}`)
	for _, want := range []string{"our change", "their change", "ours> ours", "theirs> theirs", "  | one"} {
		assert.Contains(t, details, want)
	}
	still := run(t, r.svc, "conflict_resolve", `{"action":"continue"}`)
	assert.Contains(t, still.Error, "still in conflict")

	conflicted := r.state()
	resolveBoth(t, r.svc)
	body, err := os.ReadFile(filepath.Join(r.root, "f.txt"))
	require.NoError(t, err)
	assert.Equal(t, "one\nours\ntheirs\nthree\n", string(body))

	resolved := r.state()
	r.undo()
	assert.Equal(t, conflicted, r.state(), "undo brings the conflict back, markers and stages")
	r.redo()
	assert.Equal(t, resolved, r.state())

	done := r.ok("conflict_resolve", `{"action":"continue"}`)
	assert.Contains(t, done, "merge completed")
	assert.Len(t, splitFields(git(t, r.root, "rev-list", "--parents", "-n", "1", "HEAD")), 3, "a merge commit")
}

func TestConflictApplyIsGated(t *testing.T) {
	root, svc := diverged(t, text("two"), text("ours"), text("theirs"), tool.Config{})
	conflicting(t, root, "merge", "side")
	resolver, ok := svc.Get("conflict_resolve")
	require.True(t, ok)
	for _, action := range []string{"apply", "auto", "choose", "continue", "abort"} {
		raw := json.RawMessage(`{"action":"` + action + `"}`)
		assert.True(t, tool.RequiresExplicitApproval(resolver, raw), action)
	}
	assert.False(t, tool.NeedsConfirmation(resolver, json.RawMessage(`{"action":"propose"}`)))

	for args, want := range map[string]string{
		`"resolutions":[]`: "1 blocks but 0",
		`"resolutions":[{"block":0,"strategy":"ours","rationale":""}]`:                                              "rationale",
		`"resolutions":[{"block":0,"strategy":"custom","lines":["x = [REDACTED]"],"rationale":"r"}]`:                "REDACTED",
		`"resolutions":[{"block":0,"strategy":"custom","lines":["k := \"AKIAZZZZZZZZZZZZZZZZ\""],"rationale":"r"}]`: "adds a secret",
	} {
		res := run(t, svc, "conflict_resolve", `{"action":"propose","path":"f.txt",`+args+`}`)
		if res.Error == "" {
			res = run(t, svc, "conflict_resolve", `{"action":"apply","proposal_ids":["`+regexpID(t, res.Content)+`"]}`)
		}
		assert.Contains(t, res.Error, want, args)
	}

	ok1 := run(t, svc, "conflict_resolve", `{"action":"propose","path":"f.txt","resolutions":[{"block":0,"strategy":"ours","rationale":"r"}]}`)
	id := regexpID(t, ok1.Content)
	apply := json.RawMessage(`{"action":"apply","proposal_ids":["` + id + `"]}`)
	card, ok := tool.As[tool.ConflictCard](resolver)
	require.True(t, ok)

	require.NoError(t, card.Override(apply, "theirs"))
	previewer, ok := tool.PreviewerOf(resolver)
	require.True(t, ok)
	preview, err := previewer.Preview(context.Background(), apply)
	require.NoError(t, err)
	assert.Contains(t, preview.Report, "result> theirs")

	require.NoError(t, card.Revise(apply, "keep both"))
	assert.Contains(t, run(t, svc, "conflict_resolve", string(apply)).Error, "keep both")
	require.NoError(t, card.Skip(apply))
	assert.Contains(t, run(t, svc, "conflict_resolve", string(apply)).Error, "skipped")
	assert.Contains(t, git(t, root, "status", "--porcelain"), "UU f.txt", "nothing was written")
}

func TestConflictRebaseContinuesStepByStep(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root, svc := setupWithConfig(t, tool.Config{})
	commitFiles(t, root, "base", text("two"))
	git(t, root, "switch", "-qc", "feature")
	commitFiles(t, root, "step one", map[string]string{"x.txt": "x\n"})
	commitFiles(t, root, "step two", text("mine"))
	commitFiles(t, root, "step three", map[string]string{"y.txt": "y\n"})
	git(t, root, "switch", "-q", "main")
	commitFiles(t, root, "upstream", text("upstream"))
	git(t, root, "switch", "-q", "feature")
	conflicting(t, root, "rebase", "main")

	status := run(t, svc, "conflict_resolve", `{"action":"status"}`).Content
	assert.Contains(t, status, "rebase 2/3 in progress · ours = main (upstream) · theirs = your commit ")
	resolveBoth(t, svc)
	done := run(t, svc, "conflict_resolve", `{"action":"continue"}`)
	require.Empty(t, done.Error)
	assert.Contains(t, done.Content, "rebase completed")
	assert.Equal(t, "step three\nstep two\nstep one\nupstream", git(t, root, "log", "-4", "--format=%s"))
}

func TestConflictRebaseStopsAgain(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root, svc := setupWithConfig(t, tool.Config{})
	commitFiles(t, root, "base", text("two"))
	git(t, root, "switch", "-qc", "feature")
	commitFiles(t, root, "step one", text("mine"))
	commitFiles(t, root, "step two", map[string]string{"g.txt": "feature\n"})
	git(t, root, "switch", "-q", "main")
	commitFiles(t, root, "upstream", map[string]string{"f.txt": "one\nup\nthree\n", "g.txt": "main\n"})
	git(t, root, "switch", "-q", "feature")
	conflicting(t, root, "rebase", "main")

	resolveBoth(t, svc)
	next := run(t, svc, "conflict_resolve", `{"action":"continue"}`)
	require.Empty(t, next.Error)
	assert.Contains(t, next.Content, "rebase 2/2 in progress")
	assert.Contains(t, next.Content, "g.txt")
	require.Empty(t, run(t, svc, "conflict_resolve", `{"action":"choose","path":"g.txt","side":"theirs"}`).Error)
	assert.Contains(t, run(t, svc, "conflict_resolve", `{"action":"continue"}`).Content, "rebase completed")
}

func TestConflictCherryPickAutoAndChecks(t *testing.T) {
	cfg := tool.Config{Checks: tool.ChecksConfig{Test: "false"}}
	root, svc := diverged(t, text("two"), text("same  "), text("same"), cfg)
	conflicting(t, root, "cherry-pick", "side")
	assert.Contains(t, run(t, svc, "conflict_resolve", `{"action":"status"}`).Content, "1 auto-resolvable")
	require.Empty(t, run(t, svc, "conflict_resolve", `{"action":"auto"}`).Error)
	failed := run(t, svc, "conflict_resolve", `{"action":"continue"}`)
	assert.Contains(t, failed.Error, "checks failed")
	_, err := os.Stat(filepath.Join(root, ".git", "CHERRY_PICK_HEAD"))
	assert.NoError(t, err, "still in progress")
}

func TestConflictRevert(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root, svc := setupWithConfig(t, tool.Config{})
	commitFiles(t, root, "base", text("two"))
	commitFiles(t, root, "change", text("changed"))
	commitFiles(t, root, "later", text("later"))
	conflicting(t, root, "revert", "HEAD~1")
	assert.Contains(t, run(t, svc, "conflict_resolve", `{"action":"status"}`).Content, "revert in progress")
	resolveBoth(t, svc)
	assert.Contains(t, run(t, svc, "conflict_resolve", `{"action":"continue"}`).Content, "revert completed")
}

func TestConflictChooseAndAbort(t *testing.T) {
	root, svc := diverged(t,
		map[string]string{"bin": "a\x00base", "gone.txt": "base\n"},
		map[string]string{"bin": "a\x00ours", "gone.txt": ""},
		map[string]string{"bin": "a\x00theirs", "gone.txt": "changed\n"}, tool.Config{})
	head := git(t, root, "rev-parse", "HEAD")
	conflicting(t, root, "merge", "side")
	status := run(t, svc, "conflict_resolve", `{"action":"status"}`).Content
	assert.Contains(t, status, "bin · binary · needs action=choose")
	assert.Contains(t, status, "gone.txt · delete/modify · needs action=choose")

	require.Empty(t, run(t, svc, "conflict_resolve", `{"action":"choose","path":"bin","side":"theirs"}`).Error)
	assert.NotEmpty(t, run(t, svc, "conflict_resolve", `{"action":"choose","path":"gone.txt","side":"ours"}`).Error)
	assert.NotEmpty(t, run(t, svc, "conflict_resolve", `{"action":"choose","path":"a.txt","side":"delete"}`).Error)
	aborted := run(t, svc, "conflict_resolve", `{"action":"abort"}`)
	require.Empty(t, aborted.Error)
	assert.Equal(t, head, git(t, root, "rev-parse", "HEAD"))
	assert.Empty(t, git(t, root, "status", "--porcelain"))
	backup := git(t, root, "for-each-ref", "refs/koala/backup", "--format=%(refname)")
	require.NotEmpty(t, backup)
	assert.Equal(t, "a\x00theirs", git(t, root, "show", backup+":bin"), "the backup holds the resolution")

	conflicting(t, root, "merge", "side")
	require.Empty(t, run(t, svc, "conflict_resolve", `{"action":"choose","path":"gone.txt","side":"delete"}`).Error)
	require.Empty(t, run(t, svc, "conflict_resolve", `{"action":"choose","path":"bin","side":"ours"}`).Error)
	assert.Contains(t, run(t, svc, "conflict_resolve", `{"action":"continue"}`).Content, "merge completed")
}

func regexpID(t *testing.T, out string) string {
	t.Helper()
	id := regexp.MustCompile(`res-\d+`).FindString(out)
	require.NotEmpty(t, id, out)
	return id
}

func splitFields(text string) []string { return strings.Fields(text) }

// The base recovered from the index must match what git writes with diff3.
func TestConflictStylesAgree(t *testing.T) {
	outputs := map[string]string{}
	for _, style := range []string{"merge", "diff3"} {
		root, svc := diverged(t, text("two"), text("same  "), text("same"), tool.Config{})
		git(t, root, "config", "merge.conflictStyle", style)
		conflicting(t, root, "merge", "side")
		status := run(t, svc, "conflict_resolve", `{"action":"status"}`).Content
		assert.Contains(t, status, "1 auto-resolvable", style)
		details := run(t, svc, "conflict_resolve", `{"action":"context","path":"f.txt"}`).Content
		_, blocks, _ := strings.Cut(details, "## block 0")
		outputs[style] = blocks[strings.Index(blocks, "\n"):]
		assert.Contains(t, details, "base> two", style)
		require.Empty(t, run(t, svc, "conflict_resolve", `{"action":"auto"}`).Error, style)
		body, err := os.ReadFile(filepath.Join(root, "f.txt"))
		require.NoError(t, err)
		assert.Equal(t, "one\nsame  \nthree\n", string(body), style)
	}
	assert.Equal(t, outputs["merge"], outputs["diff3"])
}
