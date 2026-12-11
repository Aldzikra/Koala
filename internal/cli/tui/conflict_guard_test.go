package tui

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/repository"
	toolpkg "github.com/aldzikra/koala/internal/tool"
)

// "Allow all" answers yes to every writer; the tool itself must still refuse a
// conflicted file.
func TestAllowAllCannotWriteConflictedFiles(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root := t.TempDir()
	sh := func(wantOK bool, args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		require.Equal(t, wantOK, err == nil, string(out))
	}
	files := []string{"code.go", "README.md", ".gitignore", ".github/workflows/ci.yml"}
	commit := func(body string) {
		for _, name := range files {
			path := filepath.Join(root, name)
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
			require.NoError(t, os.WriteFile(path, []byte("package x // "+body+"\n"), 0o600))
		}
		sh(true, "add", "-A")
		sh(true, "commit", "-qm", body)
	}
	sh(true, "init", "-q", "-b", "main")
	sh(true, "config", "user.name", "t")
	sh(true, "config", "user.email", "t@example.com")
	commit("base")
	sh(true, "switch", "-qc", "side")
	commit("theirs")
	sh(true, "switch", "-q", "main")
	commit("ours")
	sh(false, "merge", "side")
	require.NoError(t, os.Symlink("code.go", filepath.Join(root, "alias.go")))
	// Markers alone are enough, without an unmerged index entry.
	require.NoError(t, os.WriteFile(filepath.Join(root, "left.txt"), []byte("<<<<<<< a\nx\n=======\ny\n>>>>>>> b\n"), 0o600))

	svc := toolpkg.NewDefaultService(root, repository.NewService(repository.Options{}))
	m := &model{app: &app.App{Tools: svc}, perm: permissions{mode: modeAll}}
	before := map[string]string{}
	for _, name := range append(files, "left.txt") {
		body, err := os.ReadFile(filepath.Join(root, name))
		require.NoError(t, err)
		before[name] = string(body)
	}

	for _, call := range []struct{ tool, args string }{
		{"write_file", `{"path":"code.go","content":"x"}`},
		{"write_file", `{"path":"./code.go","content":"x"}`},
		{"write_file", `{"path":"alias.go","content":"x"}`},
		{"write_file", `{"path":"left.txt","content":"x"}`},
		{"edit_file", `{"path":"code.go","edits":[{"old":"ours","new":"x"}]}`},
		{"apply_changes", `{"changes":[{"op":"delete","path":"code.go"}]}`},
		{"apply_changes", `{"changes":[{"op":"rename","path":"left.txt","to":"new.txt"}]}`},
		{"docs_generate", `{"mode":"write","changes":[{"op":"edit","path":"code.go","edits":[{"old":"package","new":"// x\npackage"}]}]}`},
		{"readme_generate", `{"mode":"write","content":"# x","template":"default"}`},
		{"workflow_generate", `{"mode":"write"}`},
		{"security_check", `{"action":"fix_gitignore"}`},
		{"security_check", `{"action":"untrack"}`},
	} {
		req := app.ConfirmRequest{Tool: call.tool, Args: json.RawMessage(call.args)}
		if allow, decided := m.autoAnswer(req); decided {
			require.True(t, allow, call.tool)
		}
		result, err := svc.Execute(context.Background(), call.tool, req.Args)
		require.NoError(t, err)
		assert.Contains(t, result.Error, "conflict_resolve", call.tool+" "+call.args)
	}
	for name, body := range before {
		after, err := os.ReadFile(filepath.Join(root, name))
		require.NoError(t, err)
		assert.Equal(t, body, string(after), name)
	}
}
