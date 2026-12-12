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

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func setup(t *testing.T) (string, *tool.Service) {
	t.Helper()
	root := t.TempDir()
	git(t, root, "init")
	git(t, root, "checkout", "-b", "main")
	git(t, root, "config", "user.name", "T")
	git(t, root, "config", "user.email", "t@example.com")
	git(t, root, "config", "commit.gpgsign", "false")
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello\n"), 0o600))
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "init")
	return root, tool.NewDefaultService(root, repository.NewService(repository.Options{}))
}

func run(t *testing.T, svc *tool.Service, name, args string) tool.Result {
	t.Helper()
	res, err := svc.Execute(context.Background(), name, json.RawMessage(args))
	require.NoError(t, err)
	return res
}

func TestRegistry(t *testing.T) {
	_, svc := setup(t)
	readOnly := map[string]bool{
		"read_file": true, "list_dir": true, "grep": true,
		"git_status": true, "git_diff": true, "git_log": true, "git_branches": true,
		"code_inspect": true,
	}
	decls := svc.Declarations()
	require.Len(t, decls, 27)
	for _, decl := range decls {
		registered, ok := svc.Get(decl.Name)
		require.True(t, ok)
		assert.NotEmpty(t, decl.Description)
		assert.Equal(t, !readOnly[decl.Name], registered.RequiresConfirmation(), decl.Name)
	}
	_, err := svc.Execute(context.Background(), "rm_rf", nil)
	assert.Error(t, err)
}

func TestSandbox(t *testing.T) {
	root, svc := setup(t)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	require.NoError(t, os.WriteFile(outside, []byte("secret"), 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "link.txt")))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".env"), []byte("KEY=secret"), 0o600))

	for _, path := range []string{"../secret.txt", outside, "link.txt", ".env", ".git/config"} {
		args, _ := json.Marshal(map[string]string{"path": path, "content": "pwned"})
		assert.NotEmpty(t, run(t, svc, "read_file", string(args)).Error, path)
		assert.NotEmpty(t, run(t, svc, "write_file", string(args)).Error, path)
	}
	kept, err := os.ReadFile(outside)
	require.NoError(t, err)
	assert.Equal(t, "secret", string(kept))
	assert.NotContains(t, run(t, svc, "grep", `{"pattern":"secret"}`).Content, "KEY")
}

func TestFileTools(t *testing.T) {
	_, svc := setup(t)
	assert.Contains(t, run(t, svc, "write_file", `{"path":"dir.txt","content":"needle\n"}`).Content, "dir.txt")
	assert.Equal(t, "needle\n", run(t, svc, "read_file", `{"path":"dir.txt"}`).Content)
	assert.Contains(t, run(t, svc, "list_dir", `{"path":"."}`).Content, "dir.txt")
	assert.Contains(t, run(t, svc, "grep", `{"pattern":"NEEDLE","case_insensitive":true}`).Content, "dir.txt:1")
	assert.NotEmpty(t, run(t, svc, "grep", `{"pattern":"("}`).Error)
}

func TestGitTools(t *testing.T) {
	root, svc := setup(t)
	remote := t.TempDir()
	git(t, remote, "init", "--bare")
	git(t, root, "remote", "add", "origin", remote)
	ok := func(name, args string) tool.Result {
		t.Helper()
		res := run(t, svc, name, args)
		require.Empty(t, res.Error, name)
		return res
	}

	ok("git_switch", `{"branch":"feat/x","create":true}`)
	assert.Contains(t, ok("git_branches", `{}`).Content, "* feat/x")
	assert.Equal(t, "working tree clean", ok("git_status", `{}`).Content)
	assert.Equal(t, "no diff", ok("git_diff", `{}`).Content)

	require.NoError(t, os.WriteFile(filepath.Join(root, "new.txt"), []byte("new\n"), 0o600))
	added := ok("git_add", `{"paths":["new.txt"]}`)
	assert.Contains(t, added.Content, "A  new.txt", "the status is read after staging")
	assert.NotContains(t, added.Content, "?? new.txt")
	assert.Contains(t, ok("git_diff", `{"staged":true}`).Content, "+new")
	ok("git_commit", `{"message":"feat: new"}`)
	assert.Contains(t, ok("git_log", `{"limit":1}`).Content, "feat: new")
	ok("git_push", `{}`)
	ok("git_fetch", `{}`)
	ok("git_pull", `{}`)
	assert.Equal(t, "feat: new", git(t, remote, "log", "-1", "--format=%s", "feat/x"))

	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("changed\n"), 0o600))
	ok("git_stash", `{"action":"push","message":"wip"}`)
	assert.Equal(t, "hello\n", ok("read_file", `{"path":"a.txt"}`).Content)
	ok("git_stash", `{"action":"pop"}`)
	ok("git_commit", `{"message":"fix: a","all":true}`)
	ok("git_switch", `{"branch":"main"}`)

	for name, args := range map[string]string{
		"git_add":    `{"paths":[]}`,
		"git_commit": `{"message":"nothing"}`,
		"git_push":   `{"branch":"+main"}`,
		"git_pull":   `{"remote":"--upload-pack=id"}`,
		"git_fetch":  `{"remote":"missing"}`,
		"git_stash":  `{"action":"clear"}`,
		"git_switch": `{"branch":"-f"}`,
	} {
		assert.NotEmpty(t, run(t, svc, name, args).Error, name)
		_, err := svc.Execute(context.Background(), name, json.RawMessage(`[]`))
		assert.Error(t, err, name)
	}
}
