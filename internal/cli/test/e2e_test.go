package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/tui"
	"github.com/aldzikra/koala/internal/config"
)

type screen struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *screen) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func call(id, name, args string) string {
	return fmt.Sprintf(`[{"functionCall":{"id":%q,"name":%q,"args":%s},"thoughtSignature":"c2ln"}]`, id, name, args)
}

// TestEndToEnd drives the real TUI, assistant, SQLite session, git, and Gemini
// client; only the Gemini server is fake.
func TestEndToEnd(t *testing.T) {
	dir := t.TempDir()
	repo, remote := filepath.Join(dir, "repo"), filepath.Join(dir, "remote.git")
	require.NoError(t, os.MkdirAll(repo, 0o750))
	gitOut(t, dir, "init", "--bare", remote)
	gitOut(t, repo, "init")
	gitOut(t, repo, "checkout", "-b", "main")
	gitOut(t, repo, "config", "user.name", "T")
	gitOut(t, repo, "config", "user.email", "t@example.com")
	gitOut(t, repo, "config", "commit.gpgsign", "false")
	gitOut(t, repo, "remote", "add", "origin", remote)

	steps := []string{
		call("1", "write_file", `{"path":"hello.txt","content":"hi\n"}`),
		call("2", "git_add", `{"paths":["hello.txt"]}`),
		call("3", "git_commit", `{"message":"feat: say hi"}`),
		"503", // Gemini overload in the middle of a turn
		call("4", "git_push", `{}`),
		`[{"text":"all pushed"}]`,
	}
	var mu sync.Mutex
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		step := steps[min(len(bodies), len(steps)-1)]
		bodies = append(bodies, string(body))
		mu.Unlock()
		if step == "503" {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"error":{"code":503,"message":"high demand","status":"UNAVAILABLE"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":%s}}]}\n\n", step)
	}))
	defer server.Close()

	configFile := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(configFile, []byte("log:\n  level: error\nui:\n  layout: inline\n"), 0o600))
	t.Setenv("GEMINI_API_KEY", "fake")
	t.Setenv("KOALA_GEMINI_BASE_URL", server.URL)
	t.Setenv("KOALA_GEMINI_MAX_RETRIES", "0")
	t.Setenv("KOALA_DB_PATH", filepath.Join(dir, "koala.db"))
	t.Setenv("KOALA_REPO_ROOT", repo)
	cfg, err := config.Load(config.Options{ConfigPath: configFile, EnvFiles: []string{}})
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	application, err := app.Build(ctx, cfg)
	require.NoError(t, err)
	defer func() { _ = application.Close() }()

	input, keyboard := io.Pipe()
	out := &screen{}
	done := make(chan error, 1)
	go func() { done <- tui.Run(ctx, application, tui.Options{}, tea.WithInput(input), tea.WithOutput(out)) }()

	seen := 0
	waitFor := func(text string) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			current := out.String()
			if i := strings.Index(current[seen:], text); i >= 0 {
				seen += i + len(text)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("never saw %q in:\n%s", text, out.String()[seen:])
	}
	write := func(text string) {
		_, writeErr := io.WriteString(keyboard, text)
		require.NoError(t, writeErr)
	}
	choose := func(keys string) {
		time.Sleep(tui.DialogGuard + 50*time.Millisecond)
		write(keys)
	}

	waitFor("? help")
	write("write, commit and push")
	write("\r")
	waitFor("koala wants to run [write]")
	choose("1")
	waitFor("koala wants to run [git] add")
	choose("\x1b[B\x1b[B\r") // arrow down to "allow all"
	waitFor("high demand")   // git_commit ran without asking, then Gemini failed
	waitFor("continue")
	require.Equal(t, "feat: say hi", gitOut(t, repo, "log", "-1", "--format=%s"))

	write("continue")
	write("\r")
	waitFor("all pushed")
	require.Equal(t, "feat: say hi", gitOut(t, remote, "log", "-1", "--format=%s", "main"))

	write("/exit")
	write("\r")
	require.NoError(t, <-done)

	mu.Lock()
	defer mu.Unlock()
	var retry struct {
		Contents []json.RawMessage `json:"contents"`
	}
	require.NoError(t, json.Unmarshal([]byte(bodies[4]), &retry))
	require.Len(t, retry.Contents, 3, "the interrupted turn must be in history")
	require.Contains(t, string(retry.Contents[1]), "git_commit")
}
