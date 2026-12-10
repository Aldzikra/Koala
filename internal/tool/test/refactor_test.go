package tool_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/codeinspect"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/internal/tool"
)

func setupWithConfig(t *testing.T, cfg tool.Config) (string, *tool.Service) {
	t.Helper()
	root := t.TempDir()
	git(t, root, "init")
	git(t, root, "checkout", "-b", "main")
	git(t, root, "config", "user.name", "T")
	git(t, root, "config", "user.email", "t@example.com")
	git(t, root, "config", "commit.gpgsign", "false")
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello\nworld\n"), 0o600))
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "init")
	return root, tool.NewDefaultServiceWithConfig(root, repository.NewService(repository.Options{}), cfg)
}

func TestCodeInspectFindsProblems(t *testing.T) {
	root, svc := setupWithConfig(t, tool.Config{Refactor: tool.RefactorConfig{Limits: codeinspect.Limits{
		File: 50, Function: 10, Complexity: 3, Nesting: 2, Params: 2,
	}}})
	source := `package sample

func Exported(a, b, c, d, e, f int) int {
	total := 0
	if a > 0 {
		if b > 0 {
			if c > 0 {
				if d > 0 {
					total += a + b + c + d
				}
			}
		}
	}
	return total
}

// TODO: split this file.
`
	require.NoError(t, os.WriteFile(filepath.Join(root, "sample.go"), []byte(source), 0o600))

	out := run(t, svc, "code_inspect", `{"path":"sample.go"}`)
	require.Empty(t, out.Error)
	assert.Contains(t, out.Content, "complex_func")
	assert.Contains(t, out.Content, "deep_nesting")
	assert.Contains(t, out.Content, "many_params")
	assert.Contains(t, out.Content, "missing_doc")
	assert.Contains(t, out.Content, "→")

	limited := run(t, svc, "code_inspect", `{"path":"sample.go","limit_findings":1}`)
	assert.Contains(t, limited.Content, "more findings")
	assert.NotEmpty(t, run(t, svc, "code_inspect", `{"path":"../../etc"}`).Error)
}

func TestEditFileUniqueEdits(t *testing.T) {
	root, svc := setup(t)
	out := run(t, svc, "edit_file", `{"path":"a.txt","edits":[{"old":"hello","new":"koala"}]}`)
	require.Empty(t, out.Error)
	data, err := os.ReadFile(filepath.Join(root, "a.txt"))
	require.NoError(t, err)
	assert.Equal(t, "koala\n", string(data))
}

func TestEditFileRejectsAmbiguousAndMissing(t *testing.T) {
	_, svc := setup(t)
	require.NoError(t, os.WriteFile(filepath.Join(t.TempDir(), "unused"), nil, 0o600))
	write(t, svc, "a.txt", "same same\n")
	out := run(t, svc, "edit_file", `{"path":"a.txt","edits":[{"old":"same","new":"x"}]}`)
	assert.Contains(t, out.Error, "occurs 2 times")
	out = run(t, svc, "edit_file", `{"path":"a.txt","edits":[{"old":"absent","new":"x"}]}`)
	assert.Contains(t, out.Error, "not found")
}

func TestEditFileCreateAndSandbox(t *testing.T) {
	root, svc := setup(t)
	out := run(t, svc, "edit_file", `{"path":"new/file.txt","create":true,"content":"body\n"}`)
	require.Empty(t, out.Error)
	data, err := os.ReadFile(filepath.Join(root, "new", "file.txt"))
	require.NoError(t, err)
	assert.Equal(t, "body\n", string(data))

	assert.NotEmpty(t, run(t, svc, "edit_file", `{"path":"../escape.txt","create":true,"content":"x"}`).Error)
	assert.NotEmpty(t, run(t, svc, "edit_file", `{"path":".env","create":true,"content":"x"}`).Error)
}

func TestApplyChangesIsAllOrNothing(t *testing.T) {
	root, svc := setup(t)
	args := `{"changes":[
		{"op":"edit","path":"a.txt","edits":[{"old":"hello","new":"bye"}]},
		{"op":"edit","path":"missing.txt","edits":[{"old":"x","new":"y"}]}
	]}`
	out := run(t, svc, "apply_changes", args)
	require.NotEmpty(t, out.Error)
	data, err := os.ReadFile(filepath.Join(root, "a.txt"))
	require.NoError(t, err)
	assert.Equal(t, "hello\n", string(data), "a validated failure must not write anything")
}

func TestApplyChangesRenameDeleteAndRollback(t *testing.T) {
	root, svc := setup(t)
	out := run(t, svc, "apply_changes", `{"changes":[{"op":"rename","path":"a.txt","to":"b.txt"}]}`)
	require.Empty(t, out.Error)
	assert.NoFileExists(t, filepath.Join(root, "a.txt"))
	assert.FileExists(t, filepath.Join(root, "b.txt"))

	out = run(t, svc, "apply_changes", `{"changes":[{"op":"create","path":"c.txt","content":"c\n"},{"op":"delete","path":"b.txt"}]}`)
	require.Empty(t, out.Error)
	assert.NoFileExists(t, filepath.Join(root, "b.txt"))
	assert.FileExists(t, filepath.Join(root, "c.txt"))
	require.Contains(t, out.Content, "rollback token: ")

	rollback := run(t, svc, "apply_changes", `{"rollback":"changes-2"}`)
	require.Empty(t, rollback.Error)
	assert.FileExists(t, filepath.Join(root, "b.txt"))
	assert.NoFileExists(t, filepath.Join(root, "c.txt"))
}

func TestApplyChangesRewritesText(t *testing.T) {
	root, svc := setup(t)
	out := run(t, svc, "apply_changes", `{"changes":[
		{"op":"edit","path":"a.txt","edits":[{"old":"hello","new":"hi"}]},
		{"op":"create","path":"new.md","content":"doc\n"},
		{"op":"delete","path":"old.txt"}
	]}`)
	// old.txt never existed; validation rejects the whole transaction.
	require.NotEmpty(t, out.Error)

	require.NoError(t, os.WriteFile(filepath.Join(root, "old.txt"), []byte("gone\n"), 0o600))
	git(t, root, "add", "old.txt")
	out = run(t, svc, "apply_changes", `{"changes":[
		{"op":"edit","path":"a.txt","edits":[{"old":"hello","new":"hi"}]},
		{"op":"create","path":"new.md","content":"doc\n"},
		{"op":"delete","path":"old.txt"}
	]}`)
	require.Empty(t, out.Error)
	assert.Contains(t, out.Content, "3 files")
	data, err := os.ReadFile(filepath.Join(root, "a.txt"))
	require.NoError(t, err)
	assert.Equal(t, "hi\n", string(data))
}

func TestRunChecksUnconfiguredSuggests(t *testing.T) {
	_, svc := setup(t)
	out := run(t, svc, "run_checks", `{"which":"test"}`)
	require.Empty(t, out.Error)
	assert.Contains(t, out.Content, "checks are not configured")
	assert.Contains(t, out.Content, "koala config set checks.test")
}

func TestRunChecksPassFailAndRejectShell(t *testing.T) {
	_, svc := setupWithConfig(t, tool.Config{Checks: tool.ChecksConfig{
		Test: "true", Lint: "false", Timeout: 5 * time.Second,
	}})
	out := run(t, svc, "run_checks", `{"which":"test"}`)
	assert.Contains(t, out.Content, "PASS test")
	assert.NotContains(t, out.Content, "FAIL")

	out = run(t, svc, "run_checks", `{"which":"lint"}`)
	assert.Contains(t, out.Content, "FAIL lint")
	assert.Contains(t, out.Content, "exit 1")

	_, unsafe := setupWithConfig(t, tool.Config{Checks: tool.ChecksConfig{Test: "true; rm -rf /"}})
	out = run(t, unsafe, "run_checks", `{"which":"test"}`)
	assert.Contains(t, out.Error, "shell syntax")
}

func TestRunChecksTimeoutAndRollbackHint(t *testing.T) {
	_, svc := setupWithConfig(t, tool.Config{Checks: tool.ChecksConfig{
		Test: "sleep 2", Timeout: 50 * time.Millisecond,
	}})
	out := run(t, svc, "run_checks", `{"which":"test"}`)
	assert.Contains(t, out.Content, "FAIL test")

	_, svc = setupWithConfig(t, tool.Config{Checks: tool.ChecksConfig{Test: "false"}})
	require.Empty(t, run(t, svc, "edit_file", `{"path":"a.txt","edits":[{"old":"hello","new":"hi"}]}`).Error)
	out = run(t, svc, "run_checks", `{"which":"test"}`)
	assert.Contains(t, out.Content, "FAIL test")
	assert.Contains(t, out.Content, `apply_changes {"rollback":"changes-1"}`)
}

func TestDocsScanAndWriteGuards(t *testing.T) {
	root, svc := setup(t)
	source := "package sample\n\nfunc Exported() {}\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "sample.go"), []byte(source), 0o600))
	git(t, root, "add", "sample.go")

	out := run(t, svc, "docs_generate", `{"mode":"scan","path":"sample.go"}`)
	require.Empty(t, out.Error)
	assert.Contains(t, out.Content, "Undocumented exported symbols")
	assert.Contains(t, out.Content, "Exported")

	comment := "package sample\n\n// Exported does a thing.\nfunc Exported() {}\n"
	out = run(t, svc, "docs_generate", `{"mode":"write","changes":[
		{"op":"edit","path":"sample.go","edits":[{"old":"func Exported() {}","new":"// Exported does a thing.\nfunc Exported() {}"}]}
	]}`)
	require.Empty(t, out.Error)
	data, err := os.ReadFile(filepath.Join(root, "sample.go"))
	require.NoError(t, err)
	assert.Equal(t, comment, string(data))

	out = run(t, svc, "docs_generate", `{"mode":"write","changes":[
		{"op":"edit","path":"sample.go","edits":[{"old":"func Exported() {}","new":"func Exported() { println(1) }"}]}
	]}`)
	assert.Contains(t, out.Error, "must not change Go code")

	out = run(t, svc, "docs_generate", `{"mode":"write","changes":[
		{"op":"create","path":"docs/sample.md","content":"# sample\n"}
	]}`)
	require.Empty(t, out.Error)
	assert.FileExists(t, filepath.Join(root, "docs", "sample.md"))

	out = run(t, svc, "docs_generate", `{"mode":"write","changes":[
		{"op":"create","path":"notes.txt","content":"x"}
	]}`)
	assert.Contains(t, out.Error, "may only create README")
}

func TestDocsRejectsRenameAndDelete(t *testing.T) {
	_, svc := setup(t)
	out := run(t, svc, "docs_generate", `{"mode":"write","changes":[{"op":"delete","path":"a.txt"}]}`)
	assert.Contains(t, out.Error, "must not")
}

func write(t *testing.T, svc *tool.Service, path, content string) {
	t.Helper()
	raw, err := json.Marshal(map[string]string{"path": path, "content": content})
	require.NoError(t, err)
	require.Empty(t, run(t, svc, "write_file", string(raw)).Error)
}
