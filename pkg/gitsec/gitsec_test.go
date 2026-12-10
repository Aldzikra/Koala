package gitsec_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/gitsec"
)

// The fake credentials are assembled at run time so this file never trips the
// scanner it tests.
var (
	fakeAWS    = "AKIA" + strings.Repeat("Q", 16)
	fakeGitHub = "ghs_" + strings.Repeat("a1", 18)
)

type repo struct {
	t    *testing.T
	root string
}

func newRepo(t *testing.T) repo {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	r := repo{t: t, root: t.TempDir()}
	r.git("init", "-b", "main")
	r.git("config", "user.name", "T")
	r.git("config", "user.email", "t@example.com")
	return r
}

func (r repo) git(args ...string) {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.root
	out, err := cmd.CombinedOutput()
	require.NoError(r.t, err, string(out))
}

func (r repo) write(name, body string) {
	r.t.Helper()
	full := filepath.Join(r.root, name)
	require.NoError(r.t, os.MkdirAll(filepath.Dir(full), 0o750))
	require.NoError(r.t, os.WriteFile(full, []byte(body), 0o600))
}

func (r repo) commit(message string) {
	r.git("add", "-A")
	r.git("commit", "-m", message)
}

func (r repo) audit(opts gitsec.Options) []gitsec.Finding {
	r.t.Helper()
	findings, err := gitsec.Audit(context.Background(), git.New(r.root), opts)
	require.NoError(r.t, err)
	for _, f := range findings {
		text := f.Detail + f.Fix + f.Path
		assert.NotContains(r.t, text, fakeAWS)
		assert.NotContains(r.t, text, fakeGitHub)
	}
	return findings
}

func find(findings []gitsec.Finding, kind, path string) *gitsec.Finding {
	for i, f := range findings {
		if f.Kind == kind && f.Path == path {
			return &findings[i]
		}
	}
	return nil
}

// The Koala scenario: .env exists, .gitignore does not list it, nothing added.
func TestUnignoredEnvFile(t *testing.T) {
	r := newRepo(t)
	r.write(".gitignore", "/bin\n")
	r.commit("init")
	r.write(".env", "API_KEY="+fakeAWS+"\n")
	r.write(".env.example", "API_KEY=\n")
	r.write("id_ed25519.pub", "ssh-ed25519 AAAA\n")

	findings := r.audit(gitsec.Options{Stacks: []string{"go"}})
	env := find(findings, gitsec.UnignoredSecretFile, ".env")
	require.NotNil(t, env)
	assert.Equal(t, gitsec.Critical, env.Severity)
	assert.Nil(t, find(findings, gitsec.UnignoredSecretFile, ".env.example"))
	assert.Nil(t, find(findings, gitsec.UnignoredSecretFile, "id_ed25519.pub"))

	missing := find(findings, gitsec.GitignoreMissing, ".gitignore")
	require.NotNil(t, missing)
	assert.Contains(t, missing.Detail, ".env")
	assert.Contains(t, missing.Detail, "coverage.out")
	assert.NotContains(t, missing.Detail, "/bin")
	assert.Equal(t, gitsec.Critical, findings[0].Severity, "worst first")
}

func TestTrackedSecretFiles(t *testing.T) {
	r := newRepo(t)
	r.write("deploy/server.pem", "x\n")
	r.write(".aws/credentials", "x\n")
	r.write(".npmrc", "//registry.npmjs.org/:_authToken=abc123\n")
	r.write("sub/.pypirc", "[pypi]\nindex = https://example.test\n")
	r.commit("init")
	findings := r.audit(gitsec.Options{})
	for _, path := range []string{"deploy/server.pem", ".aws/credentials", ".npmrc"} {
		assert.NotNil(t, find(findings, gitsec.TrackedSecretFile, path), path)
	}
	assert.Nil(t, find(findings, gitsec.TrackedSecretFile, "sub/.pypirc"), "no token, not secret")

	allowed := r.audit(gitsec.Options{AllowPaths: []string{"deploy/", ".aws/credentials", ".npmrc"}})
	assert.False(t, gitsec.HasCritical(allowed))
	require.NotNil(t, find(allowed, gitsec.TrackedSecretFile, "deploy/server.pem"))
	assert.Contains(t, find(allowed, gitsec.TrackedSecretFile, "deploy/server.pem").Detail, "security.allow_paths")
}

func TestStagedAndHistorySecrets(t *testing.T) {
	r := newRepo(t)
	r.write("old.go", "package a\n\nconst key = \""+fakeAWS+"\"\n")
	r.commit("leak")
	r.write("old.go", "package a\n")
	r.commit("remove")
	r.write("config.go", "package a\n\nvar t = \""+fakeGitHub+"\"\nvar u = client.Token()\n")
	r.git("add", "config.go")

	findings := r.audit(gitsec.Options{History: true})
	staged := find(findings, gitsec.SecretInStaged, "config.go")
	require.NotNil(t, staged)
	assert.Equal(t, 3, staged.Line)
	assert.Contains(t, staged.Detail, "ghs_…")
	history := find(findings, gitsec.SecretInHistory, "old.go")
	require.NotNil(t, history)
	assert.Equal(t, gitsec.Warning, history.Severity)

	limited := r.audit(gitsec.Options{History: true, HistoryLimit: 1})
	assert.Nil(t, find(limited, gitsec.SecretInHistory, "old.go"), "outside the limit")
}

func TestConfigCredentials(t *testing.T) {
	r := newRepo(t)
	r.git("remote", "add", "origin", "https://bob:"+fakeGitHub+"@github.com/acme/demo.git")
	r.git("config", "http.extraheader", "AUTHORIZATION: basic Zm9vOmJhcg==")
	findings := r.audit(gitsec.Options{})
	assert.NotNil(t, find(findings, gitsec.RemoteURLAuth, ".git/config"))
	assert.NotNil(t, find(findings, gitsec.ConfigAuth, ".git/config"))
}

func TestGuardAndStagedScopes(t *testing.T) {
	r := newRepo(t)
	r.write("a.txt", "a\n")
	r.commit("init")
	r.write(".env", "x\n")
	r.write("a.txt", "password = \"hunter2hunter2\"\n")

	assert.Empty(t, r.audit(gitsec.Options{Scope: gitsec.ScopeStaged}))
	guard := r.audit(gitsec.Options{Scope: gitsec.ScopeGuard})
	assert.Len(t, guard, 1)
	all := r.audit(gitsec.Options{Scope: gitsec.ScopeGuard, Worktree: true})
	assert.NotNil(t, find(all, gitsec.SecretInStaged, "a.txt"), "commit -a includes the working tree")

	r.git("add", ".env")
	assert.NotNil(t, find(r.audit(gitsec.Options{Scope: gitsec.ScopeStaged}), gitsec.TrackedSecretFile, ".env"))
}

func TestIgnorePlanAndAppend(t *testing.T) {
	r := newRepo(t)
	r.write("credentials.json", "{}\n")
	plan, err := gitsec.IgnorePlan(context.Background(), git.New(r.root), gitsec.Options{})
	require.NoError(t, err)
	assert.Equal(t, []string{".env", "*.pem", "*.key", "/credentials.json"}, plan)

	once := gitsec.AppendIgnores("/bin", plan)
	assert.Equal(t, once, gitsec.AppendIgnores(once, plan), "idempotent")
	assert.Equal(t, 1, strings.Count(gitsec.AppendIgnores(once, []string{"/x"}), gitsec.GitignoreHeader))
}

func TestFindSecretIgnoresCode(t *testing.T) {
	for _, line := range []string{
		"token := client.Token()", "Token: userToken,", "password = ${DB_PASSWORD}",
		"url := \"postgres://user:$PASS@db\"", "secret := loadSecret",
		`"var token = \""+fake+"\""`,
	} {
		_, found := git.FindSecret(line)
		assert.False(t, found, line)
	}
	for _, line := range []string{
		"password: s3cretvalue99", `"api_key": "abcdefgh1234"`, "redis://:pa55word@host:6379",
	} {
		_, found := git.FindSecret(line)
		assert.True(t, found, line)
	}
	assert.Equal(t, "…", gitsec.Redact("abc"))
}

func TestPushCannotDelete(t *testing.T) {
	r := newRepo(t)
	err := git.New(r.root).Push(context.Background(), git.PushOptions{Branch: ":main"})
	assert.Error(t, err)
}
