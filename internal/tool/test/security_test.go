package tool_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/tool"
)

// fakeKey is assembled at run time so this file never trips the scanner.
var fakeKey = "AKIA" + strings.Repeat("Z", 16)

func setupSecurity(t *testing.T, allow ...string) (string, *tool.Service) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	return setupWithConfig(t, tool.Config{Security: tool.SecurityConfig{AllowPaths: allow}})
}

func TestGuardBlocksUnignoredEnv(t *testing.T) {
	root, svc := setupSecurity(t)
	writeRepoFile(t, root, ".env", "KEY="+fakeKey+"\n")
	writeRepoFile(t, root, "b.txt", "b\n")

	for name, args := range map[string]string{
		"git_add":    `{"paths":["."]}`,
		"git_commit": `{"message":"feat: x"}`,
		"git_ops":    `{"action":"stage_hunks","path":"b.txt"}`,
		"github_ops": `{"action":"pr_create","title":"x"}`,
	} {
		if _, ok := svc.Get(name); !ok {
			continue
		}
		res := run(t, svc, name, args)
		assert.Contains(t, res.Error, "security guard", name)
		assert.Contains(t, res.Error, ".env", name)
		assert.NotContains(t, res.Error, fakeKey, name)
	}
	assert.NotContains(t, git(t, root, "ls-files"), ".env")

	// Allow-all only answers the permission prompt; the guard sits inside Run.
	add, _ := svc.Get("git_add")
	assert.True(t, tool.NeedsConfirmation(add, json.RawMessage(`{"paths":["."]}`)))
	assert.False(t, tool.RequiresExplicitApproval(add, json.RawMessage(`{}`)))
}

func TestGuardBlocksStagedSecretAndAllowPaths(t *testing.T) {
	root, svc := setupSecurity(t)
	writeRepoFile(t, root, "config.go", "package a\n\nconst k = \""+fakeKey+"\"\n")
	git(t, root, "add", "config.go")
	res := run(t, svc, "git_ops", `{"action":"semantic_commit","message":"feat: x"}`)
	assert.Contains(t, res.Error, "config.go:3")
	// Restaging the fixed file is how the developer gets out.
	writeRepoFile(t, root, "config.go", "package a\n")
	assert.Empty(t, run(t, svc, "git_add", `{"paths":["config.go"]}`).Error)

	root, svc = setupSecurity(t, "testdata/")
	writeRepoFile(t, root, "testdata/fixture.pem", fakeKey+"\n")
	added := run(t, svc, "git_add", `{"paths":["."]}`)
	require.Empty(t, added.Error)
	assert.Contains(t, added.Content, "allowed by security.allow_paths: testdata/fixture.pem")
	assert.Empty(t, run(t, svc, "git_commit", `{"message":"test: fixture"}`).Error)
}

func TestGuardBlocksCreatingSecretFiles(t *testing.T) {
	root, svc := setupSecurity(t)
	for name, args := range map[string]string{
		"write_file":    `{"path":"credentials.json","content":"{}"}`,
		"edit_file":     `{"path":"credentials.json","create":true,"content":"{}"}`,
		"apply_changes": `{"changes":[{"op":"create","path":"credentials.json","content":"{}"}]}`,
	} {
		assert.Contains(t, run(t, svc, name, args).Error, "security guard", name)
	}
	assert.NoFileExists(t, filepath.Join(root, "credentials.json"))
	assert.Empty(t, run(t, svc, "write_file", `{"path":"ok.txt","content":"ok"}`).Error)
}

func TestSecurityFixGitignoreIsIdempotent(t *testing.T) {
	root, svc := setupSecurity(t)
	writeRepoFile(t, root, ".env", "KEY="+fakeKey+"\n")
	scan := run(t, svc, "security_check", `{"action":"scan"}`)
	assert.Contains(t, scan.Content, "unignored_secret_file")
	assert.NotContains(t, scan.Content, fakeKey)

	check, _ := svc.Get("security_check")
	assert.False(t, tool.NeedsConfirmation(check, json.RawMessage(`{"action":"scan"}`)))
	assert.True(t, tool.NeedsConfirmation(check, json.RawMessage(`{"action":"fix_gitignore"}`)))
	previewer, ok := tool.PreviewerOf(check)
	require.True(t, ok)
	preview, err := previewer.Preview(t.Context(), json.RawMessage(`{"action":"fix_gitignore"}`))
	require.NoError(t, err)
	assert.Contains(t, preview.After, "# Added by koala security_check\n.env\n")

	require.Empty(t, run(t, svc, "security_check", `{"action":"fix_gitignore"}`).Error)
	first := readFile(t, root, ".gitignore")
	assert.Equal(t, preview.After, first)
	again := run(t, svc, "security_check", `{"action":"fix_gitignore"}`)
	assert.Contains(t, again.Content, "already covers")
	assert.Equal(t, first, readFile(t, root, ".gitignore"))
	assert.Empty(t, run(t, svc, "git_add", `{"paths":["."]}`).Error)
}

func TestSecurityUntrackKeepsTheFile(t *testing.T) {
	root, svc := setupSecurity(t)
	writeRepoFile(t, root, ".env", "KEY="+fakeKey+"\n")
	git(t, root, "add", "-f", ".env")
	git(t, root, "commit", "-m", "oops")
	remote := t.TempDir()
	git(t, remote, "init", "--bare")
	git(t, root, "remote", "add", "origin", remote)
	git(t, root, "push", "-u", "origin", "main")

	scan := run(t, svc, "security_check", `{"action":"scan","history":true}`)
	assert.Contains(t, scan.Content, "tracked_secret_file")
	assert.Contains(t, scan.Content, "git filter-repo")
	assert.NotContains(t, scan.Content, fakeKey)
	assert.Contains(t, run(t, svc, "security_check", `{"action":"untrack","paths":["a.txt"]}`).Error, "not a tracked secret file")

	res := run(t, svc, "security_check", `{"action":"untrack"}`)
	require.Empty(t, res.Error)
	assert.Contains(t, res.Content, "Rotate")
	assert.FileExists(t, filepath.Join(root, ".env"))
	assert.NotContains(t, git(t, root, "ls-files"), ".env")
	assert.Contains(t, readFile(t, root, ".gitignore"), "/.env")
	assert.Empty(t, run(t, svc, "git_commit", `{"message":"chore: untrack env"}`).Error)
}

func readFile(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	require.NoError(t, err)
	return string(data)
}

func TestDiffsAreMasked(t *testing.T) {
	root, svc := setupSecurity(t)
	writeRepoFile(t, root, "a.txt", "token := client.Token()\n"+fakeKey+"\n-----BEGIN PRIVATE KEY-----\nMIIabc\n-----END PRIVATE KEY-----\n")
	for name, args := range map[string]string{
		"git_diff": `{}`,
		"git_ops":  `{"action":"hunks","path":"a.txt"}`,
	} {
		out := run(t, svc, name, args).Content
		assert.NotContains(t, out, fakeKey, name)
		assert.NotContains(t, out, "MIIabc", name)
		assert.Contains(t, out, "client.Token()", name)
	}
}

func TestWorkflowSecurityJob(t *testing.T) {
	root, svc := setupSecurity(t)
	writeRepoFile(t, root, "go.mod", "module x\n\ngo 1.27\n")
	res := run(t, svc, "workflow_generate", `{"mode":"write","security":true}`)
	require.Empty(t, res.Error)
	body := readFile(t, root, ".github/workflows/ci.yml")
	assert.Contains(t, body, "koala security")
	assert.Contains(t, body, "gitleaks/gitleaks-action@v2")
}
