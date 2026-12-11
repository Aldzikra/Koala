package tool_test

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/journal"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/internal/session"
	"github.com/aldzikra/koala/internal/tool"
)

type undoRepo struct {
	t    *testing.T
	root string
	svc  *tool.Service
	log  *journal.Service
	dir  string
}

func setupUndo(t *testing.T, allow ...string) undoRepo {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	db, err := session.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	dir := t.TempDir()
	log := journal.NewService(journal.NewRepository(db), dir)
	root, svc := setupWithConfig(t, tool.Config{Journal: log, Security: tool.SecurityConfig{AllowPaths: allow}})
	return undoRepo{t: t, root: root, svc: svc, log: log, dir: dir}
}

// ok runs a tool that must succeed.
func (r undoRepo) ok(name, args string) string {
	r.t.Helper()
	res := run(r.t, r.svc, name, args)
	require.Empty(r.t, res.Error, name+" "+args)
	require.NotContains(r.t, res.Content, "not recorded")
	return res.Content
}

func (r undoRepo) undo() string { return r.ok("undo", `{"action":"undo","last":true}`) }
func (r undoRepo) redo() string { return r.ok("undo", `{"action":"redo"}`) }

func (r undoRepo) refused(args, want string) {
	r.t.Helper()
	res := run(r.t, r.svc, "undo", args)
	assert.Contains(r.t, res.Error, want, args)
}

// state is everything undo promises to restore.
func (r undoRepo) state() string {
	r.t.Helper()
	parts := []string{
		git(r.t, r.root, "for-each-ref", "refs/heads"),
		git(r.t, r.root, "symbolic-ref", "HEAD"),
		git(r.t, r.root, "ls-files", "-s"),
		git(r.t, r.root, "stash", "list", "--format=%H"),
	}
	require.NoError(r.t, filepath.WalkDir(r.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			if d != nil && d.Name() == ".git" {
				return fs.SkipDir
			}
			return err
		}
		body, err := os.ReadFile(path)
		parts = append(parts, path+"="+string(body))
		return err
	}))
	return strings.Join(parts, "\n")
}

// roundTrip checks action → undo → before, then redo → after → undo → before.
func (r undoRepo) roundTrip(name, args string) {
	r.t.Helper()
	before := r.state()
	r.ok(name, args)
	after := r.state()
	require.NotEqual(r.t, before, after, "the action changed nothing")
	r.undo()
	assert.Equal(r.t, before, r.state(), "undo %s %s", name, args)
	r.redo()
	assert.Equal(r.t, after, r.state(), "redo %s %s", name, args)
	r.undo()
	assert.Equal(r.t, before, r.state(), "second undo")
}

func TestUndoRoundTrips(t *testing.T) {
	dirty := func(r undoRepo) { writeRepoFile(r.t, r.root, "a.txt", "changed\nworld\n") }
	staged := func(r undoRepo) { dirty(r); git(r.t, r.root, "add", "a.txt") }
	side := func(r undoRepo) { git(r.t, r.root, "branch", "side") }
	cases := map[string]struct {
		prepare    func(undoRepo)
		tool, args string
	}{
		"git_add new and modified": {
			func(r undoRepo) { dirty(r); writeRepoFile(r.t, r.root, "new.txt", "n\n") },
			"git_add", `{"paths":["."]}`,
		},
		"stage_hunks":     {dirty, "git_ops", `{"action":"stage_hunks","path":"a.txt"}`},
		"unstage":         {staged, "git_ops", `{"action":"unstage","path":"a.txt"}`},
		"git_commit":      {staged, "git_commit", `{"message":"feat: x"}`},
		"semantic_commit": {staged, "git_ops", `{"action":"semantic_commit","message":"feat: x"}`},
		"git_switch":      {side, "git_switch", `{"branch":"side"}`},
		"switch create":   {nil, "git_switch", `{"branch":"topic","create":true}`},
		"branch create":   {nil, "git_ops", `{"action":"branch","sub":"create","name":"topic"}`},
		"branch rename":   {side, "git_ops", `{"action":"branch","sub":"rename","name":"side","new_name":"other"}`},
		"branch delete":   {side, "git_ops", `{"action":"branch","sub":"delete","name":"side"}`},
		"write_file new":  {nil, "write_file", `{"path":"dir/new.txt","content":"n\n"}`},
		"write_file":      {nil, "write_file", `{"path":"a.txt","content":"other\n"}`},
		"edit_file":       {nil, "edit_file", `{"path":"a.txt","edits":[{"old":"hello","new":"bye"}]}`},
		"apply_changes": {nil, "apply_changes",
			`{"changes":[{"op":"rename","path":"a.txt","to":"b.txt"},{"op":"create","path":"c.txt","content":"c\n"}]}`},
		"apply delete":      {nil, "apply_changes", `{"changes":[{"op":"delete","path":"a.txt"}]}`},
		"docs_generate":     {nil, "docs_generate", `{"mode":"write","changes":[{"op":"create","path":"docs/x.md","content":"# x\n"}]}`},
		"readme write":      {nil, "readme_generate", `{"mode":"write","content":"# T\n"}`},
		"fix_gitignore":     {nil, "security_check", `{"action":"fix_gitignore"}`},
		"stash push":        {dirty, "git_stash", `{"action":"push","message":"wip"}`},
		"stash push staged": {staged, "git_ops", `{"action":"stash","sub":"push"}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := setupUndo(t)
			if tc.prepare != nil {
				tc.prepare(r)
			}
			if name == "stash push" || name == "stash push staged" {
				// A repeated push is a new commit, so only undo is compared.
				before := r.state()
				r.ok(tc.tool, tc.args)
				r.undo()
				assert.Equal(t, before, r.state())
				r.redo()
				r.undo()
				assert.Equal(t, before, r.state())
				return
			}
			r.roundTrip(tc.tool, tc.args)
		})
	}
}

func TestUndoStashDropAndPop(t *testing.T) {
	for _, sub := range []string{"drop", "pop"} {
		r := setupUndo(t)
		writeRepoFile(t, r.root, "a.txt", "wip\n")
		git(t, r.root, "stash", "push", "-m", "wip")
		before := git(t, r.root, "stash", "list", "--format=%H %gs")
		r.ok("git_ops", `{"action":"stash","sub":"`+sub+`"}`)
		assert.Empty(t, git(t, r.root, "stash", "list"))
		r.undo()
		assert.Equal(t, before, git(t, r.root, "stash", "list", "--format=%H %gs"), sub)
		r.redo()
		assert.Empty(t, git(t, r.root, "stash", "list"), sub)
	}
}

func TestUndoUntrackNeedsAllowPaths(t *testing.T) {
	r := setupUndo(t)
	writeRepoFile(t, r.root, "id_rsa", "private\n")
	git(t, r.root, "add", "-f", "id_rsa")
	git(t, r.root, "commit", "-qm", "oops")
	before := r.state()
	r.ok("security_check", `{"action":"untrack"}`)
	r.refused(`{"action":"undo","last":true}`, "security guard")

	allowed := tool.NewDefaultServiceWithConfig(r.root, repository.NewService(repository.Options{}),
		tool.Config{Journal: r.log, Security: tool.SecurityConfig{AllowPaths: []string{"id_rsa"}}})
	r.svc = allowed
	r.undo()
	assert.Equal(t, before, r.state())
}

func TestUndoBranchCleanupRestoresLocalBranch(t *testing.T) {
	log := setupUndo(t).log
	c := newCleanupRepo(t)
	tip := c.branch("feat/done", "MERGED")
	svc := tool.NewDefaultServiceWithConfig(c.root, repository.NewService(repository.Options{}),
		tool.Config{Journal: log, GitHub: tool.DefaultGitHubConfig(c.root)})
	r := undoRepo{t: t, root: c.root, svc: svc, log: log}
	out := r.ok("github_ops", `{"action":"branch_cleanup","branch":"feat/done"}`)
	require.Contains(t, out, "deleted local")
	r.undo()
	assert.Equal(t, tip, git(t, c.root, "rev-parse", "feat/done"))
	assert.Contains(t, r.ok("undo", `{"action":"list"}`), "✗ remote — cannot undo")
}

func TestUndoRefusesChangedState(t *testing.T) {
	r := setupUndo(t)
	r.ok("write_file", `{"path":"a.txt","content":"koala\n"}`)
	writeRepoFile(t, r.root, "a.txt", "mine\n")
	r.refused(`{"action":"undo","last":true}`, "a.txt was modified since")

	r = setupUndo(t)
	writeRepoFile(t, r.root, "a.txt", "x\n")
	r.ok("git_add", `{"paths":["a.txt"]}`)
	r.ok("git_commit", `{"message":"feat: x"}`)
	git(t, r.root, "commit", "--allow-empty", "-qm", "mine")
	r.refused(`{"action":"undo","last":true}`, "branch main is now")
	r.refused(`{"action":"undo","id":1}`, "undo #2 first")

	r = setupUndo(t)
	r.ok("git_switch", `{"branch":"topic","create":true}`)
	git(t, r.root, "commit", "--allow-empty", "-qm", "new work")
	r.refused(`{"action":"undo","last":true}`, "branch topic is now")
}

func TestUndoOrderAndRedo(t *testing.T) {
	r := setupUndo(t)
	r.ok("write_file", `{"path":"a.txt","content":"one\n"}`)
	r.ok("write_file", `{"path":"a.txt","content":"two\n"}`)
	r.refused(`{"action":"undo","id":1}`, "undo #2 first")
	r.undo()
	r.undo()
	r.refused(`{"action":"undo","id":1}`, "already undone")
	r.redo()
	r.redo()
	assert.Contains(t, r.state(), "a.txt=two\n")
	r.refused(`{"action":"redo"}`, "nothing to redo")
	r.undo()
	writeRepoFile(t, r.root, "a.txt", "mine\n")
	r.refused(`{"action":"redo"}`, "modified since")
}

func TestUndoPushedCommitOffersRevert(t *testing.T) {
	r := setupUndo(t)
	remote := t.TempDir()
	git(t, remote, "init", "--bare")
	git(t, r.root, "remote", "add", "origin", remote)
	writeRepoFile(t, r.root, "a.txt", "x\n")
	r.ok("git_add", `{"paths":["a.txt"]}`)
	r.ok("git_commit", `{"message":"feat: x"}`)
	r.ok("git_push", `{"set_upstream":true}`)
	head := git(t, r.root, "rev-parse", "HEAD")

	r.refused(`{"action":"undo","last":true}`, "already pushed")
	r.refused(`{"action":"undo","last":true}`, "revert=true")
	r.refused(`{"action":"undo","id":3}`, "remote — cannot undo; revert the commit and push again")
	assert.Equal(t, head, git(t, r.root, "rev-parse", "HEAD"))

	r.ok("undo", `{"action":"undo","last":true,"revert":true}`)
	assert.Equal(t, head, git(t, r.root, "rev-parse", "HEAD~1"))
	assert.Equal(t, "hello\nworld", git(t, r.root, "show", "HEAD:a.txt"))
}

func TestUndoNeverSavesSensitiveContent(t *testing.T) {
	r := setupUndo(t)
	writeRepoFile(t, r.root, "credentials.json", `{"k":"old"}`)
	writeRepoFile(t, r.root, "big.txt", strings.Repeat("a", 3<<20))
	writeRepoFile(t, r.root, ".gitignore", "credentials.json\n")
	r.ok("write_file", `{"path":"credentials.json","content":"{}"}`)
	r.ok("write_file", `{"path":"big.txt","content":"small\n"}`)

	list := r.ok("undo", `{"action":"list"}`)
	assert.Contains(t, list, "sensitive file pattern")
	assert.Contains(t, list, "larger than 2 MB")
	r.refused(`{"action":"undo","last":true}`, "nothing to undo")
	require.NoError(t, filepath.WalkDir(r.dir, func(path string, d fs.DirEntry, err error) error {
		assert.False(t, err == nil && !d.IsDir(), "saved %s", path)
		return err
	}))
}

func TestUndoPreviewShowsDiffAndMasks(t *testing.T) {
	r := setupUndo(t)
	r.ok("write_file", `{"path":"a.txt","content":"koala\n"}`)
	undo, _ := r.svc.Get("undo")
	previewer, ok := tool.PreviewerOf(undo)
	require.True(t, ok)
	preview, err := previewer.Preview(context.Background(), json.RawMessage(`{"action":"undo","last":true}`))
	require.NoError(t, err)
	assert.Contains(t, preview.Patch, "-koala")
	assert.Contains(t, preview.Patch, "+hello")
	assert.Contains(t, preview.Notes[0], "#1 write_file")
	assert.True(t, tool.RequiresExplicitApproval(undo, json.RawMessage(`{"action":"undo"}`)))
	assert.False(t, tool.NeedsConfirmation(undo, json.RawMessage(`{"action":"list"}`)))
}

func TestUndoFirstCommit(t *testing.T) {
	r := setupUndo(t)
	git(t, r.root, "update-ref", "-d", "HEAD")
	before := git(t, r.root, "ls-files", "-s")
	r.ok("git_commit", `{"message":"feat: first"}`)
	head := git(t, r.root, "rev-parse", "HEAD")
	r.undo()
	assert.Empty(t, git(t, r.root, "for-each-ref", "refs/heads"))
	assert.Equal(t, before, git(t, r.root, "ls-files", "-s"))
	r.redo()
	assert.Equal(t, head, git(t, r.root, "rev-parse", "HEAD"))
}
