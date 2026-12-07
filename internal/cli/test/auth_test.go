package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAuth runs the built binary: a good key is saved privately, a rejected one
// must not replace it, and neither is ever printed.
func TestAuth(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("x-goog-api-key") != "good-key" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"code":400,"message":"API key not valid.","status":"INVALID_ARGUMENT"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"pong"}]}}]}`)
	}))
	defer server.Close()

	home := t.TempDir()
	binary := filepath.Join(home, "koala-test")
	out, err := exec.Command("go", "build", "-o", binary, "github.com/aldzikra/koala/cmd/koala").CombinedOutput()
	require.NoError(t, err, string(out))
	run := func(stdin string, args ...string) (string, error) {
		cmd := exec.Command(binary, args...)
		cmd.Dir = t.TempDir()
		cmd.Env = []string{"HOME=" + home, "KOALA_GEMINI_BASE_URL=" + server.URL, "PATH=" + os.Getenv("PATH")}
		cmd.Stdin = strings.NewReader(stdin)
		combined, runErr := cmd.CombinedOutput()
		assert.NotContains(t, string(combined), "-key\n")
		assert.NotContains(t, string(combined), "good-key")
		return string(combined), runErr
	}
	configFile := filepath.Join(home, ".koala", "config.yaml")

	text, err := run("", "auth", "status")
	require.NoError(t, err)
	assert.Contains(t, text, "not set")

	text, err = run("good-key\n", "auth")
	require.NoError(t, err, text)
	info, err := os.Stat(configFile)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	text, err = run("wrong\n", "auth")
	require.Error(t, err)
	assert.Contains(t, text, "nothing was changed")
	saved, err := os.ReadFile(configFile)
	require.NoError(t, err)
	assert.Contains(t, string(saved), "good-key")

	_, err = run("", "auth", "remove")
	require.NoError(t, err)
	saved, err = os.ReadFile(configFile)
	require.NoError(t, err)
	assert.NotContains(t, string(saved), "good-key")
}

// TestProviders connects two providers once and switches between them in later
// runs without entering a key again.
func TestProviders(t *testing.T) {
	var mu sync.Mutex
	var used []string
	reset := func() {
		mu.Lock()
		defer mu.Unlock()
		used = nil
	}
	keys := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), used...)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		used = append(used, r.Header.Get("Authorization"))
		mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = io.WriteString(w, `{"data":[{"id":"m"}]}`)
			return
		}
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"pong\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()

	home := t.TempDir()
	binary := filepath.Join(home, "koala-test")
	out, err := exec.Command("go", "build", "-o", binary, "github.com/aldzikra/koala/cmd/koala").CombinedOutput()
	require.NoError(t, err, string(out))
	run := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir = t.TempDir() // every run is another project
		// Ambient keys of other tools must not be picked up.
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "OPENAI_API_KEY=ambient", "OPENAI_BASE_URL=http://127.0.0.1:1"}
		cmd.Stdin = strings.NewReader(stdin)
		combined, runErr := cmd.CombinedOutput()
		require.NoError(t, runErr, string(combined))
		return string(combined)
	}

	run("key-groq\n", "auth", "--provider", "groq", "--model", "llama", "--base-url", server.URL)
	run("key-custom\n", "auth", "--provider", "custom", "--model", "mine", "--base-url", server.URL)

	reset()
	assert.Contains(t, run("", "hello"), "pong")
	assert.Equal(t, []string{"Bearer key-custom"}, keys())

	assert.Contains(t, run("", "provider", "groq"), "llama")
	reset()
	run("", "hello again")
	assert.Equal(t, []string{"Bearer key-groq"}, keys())

	status := run("", "auth", "status")
	assert.Contains(t, status, "> Groq")
	assert.Contains(t, status, "Other OpenAI-compatible server")
	assert.NotContains(t, status, "key-groq")
	run("", "model", "llama-2")
	assert.Equal(t, "llama-2\n", run("", "model"))
}
