package tool_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/tool"
)

func finishMerge(t *testing.T, root string, svc *tool.Service) {
	t.Helper()
	done := run(t, svc, "conflict_resolve", `{"action":"continue"}`)
	require.Empty(t, done.Error)
	assert.Contains(t, done.Content, "merge completed")
	assert.Len(t, splitFields(git(t, root, "rev-list", "--parents", "-n", "1", "HEAD")), 3, "a merge commit")
	assert.Empty(t, git(t, root, "status", "--porcelain"))
}

func choose(t *testing.T, svc *tool.Service, path, side string) {
	t.Helper()
	res := run(t, svc, "conflict_resolve", `{"action":"choose","path":"`+path+`","side":"`+side+`"}`)
	require.Empty(t, res.Error, path+" "+side)
}

func TestConflictAddAddFlow(t *testing.T) {
	root, svc := diverged(t, map[string]string{"base.txt": "b\n"},
		map[string]string{"f.txt": "ours\n"}, map[string]string{"f.txt": "theirs\n"}, tool.Config{})
	conflicting(t, root, "merge", "side")
	assert.Contains(t, run(t, svc, "conflict_resolve", `{"action":"status"}`).Content, "f.txt · add/add · 1 blocks · 0 auto-resolvable")
	assert.Contains(t, run(t, svc, "conflict_resolve", `{"action":"auto"}`).Error, "no block is safe")
	resolveBoth(t, svc)
	finishMerge(t, root, svc)
	body, err := os.ReadFile(filepath.Join(root, "f.txt"))
	require.NoError(t, err)
	assert.Equal(t, "ours\ntheirs\n", string(body))
}

const movable = "one\ntwo\nthree\nfour\nfive\nsix\n"

// renamed builds a merge where main and side treat old.txt differently.
func renamed(t *testing.T, ours, theirs []string) (string, *tool.Service) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root, svc := setupWithConfig(t, tool.Config{})
	commitFiles(t, root, "base", map[string]string{"old.txt": movable})
	git(t, root, "switch", "-qc", "side")
	git(t, root, theirs...)
	git(t, root, "commit", "-qm", "their change")
	git(t, root, "switch", "-q", "main")
	git(t, root, ours...)
	git(t, root, "commit", "-qm", "our change")
	conflicting(t, root, "merge", "side")
	return root, svc
}

func TestConflictRenameRenameFlow(t *testing.T) {
	root, svc := renamed(t, []string{"mv", "old.txt", "mine.txt"}, []string{"mv", "old.txt", "yours.txt"})
	status := run(t, svc, "conflict_resolve", `{"action":"status"}`).Content
	for _, name := range []string{"old.txt", "mine.txt", "yours.txt"} {
		assert.Contains(t, status, name+" · rename · needs action=choose")
	}
	choose(t, svc, "old.txt", "delete")
	choose(t, svc, "mine.txt", "ours")
	choose(t, svc, "yours.txt", "delete")
	finishMerge(t, root, svc)
	assert.Equal(t, "a.txt\nmine.txt", git(t, root, "ls-files"))
}

func TestConflictRenameDeleteFlow(t *testing.T) {
	for side, want := range map[string]string{"ours": "a.txt\nnew.txt", "delete": "a.txt"} {
		root, svc := renamed(t, []string{"mv", "old.txt", "new.txt"}, []string{"rm", "-q", "old.txt"})
		assert.Contains(t, run(t, svc, "conflict_resolve", `{"action":"status"}`).Content, "needs action=choose")
		choose(t, svc, "new.txt", side)
		finishMerge(t, root, svc)
		assert.Equal(t, want, git(t, root, "ls-files"), side)
	}
}
