package config_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/config"
)

// isolateHome points HOME at a temp dir so tests never read the developer's
// real ~/.koala/config.yaml.
func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, key := range []string{
		"KOALA_GEMINI_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY",
		"KOALA_GEMINI_MODEL", "GEMINI_MODEL", "KOALA_GEMINI_BASE_URL",
		"KOALA_GEMINI_TIMEOUT", "KOALA_GEMINI_MAX_RETRIES", "KOALA_GEMINI_TEMPERATURE", "KOALA_GEMINI_MAX_OUTPUT_TOKENS",
		"KOALA_LLM_TIMEOUT", "KOALA_LLM_MAX_RETRIES", "KOALA_LLM_TEMPERATURE", "KOALA_LLM_MAX_OUTPUT_TOKENS",
		"KOALA_LOG_LEVEL", "KOALA_HTTP_ADDR", "KOALA_REPO_ROOT", "KOALA_PROMPTS_DIR", "KOALA_DB_PATH",
		"KOALA_GITHUB_ENABLED", "KOALA_GITHUB_POLL_CHECKS", "KOALA_GITHUB_DEFAULT_MERGE", "KOALA_GITHUB_REQUIRE_CONFIRM_MERGE",
		"KOALA_GITHUB_TIMEOUT", "KOALA_UI_REPAINT_INTERVAL",
	} {
		t.Setenv(key, "")
	}
	return home
}

func load(t *testing.T, opts config.Options) *config.Config {
	t.Helper()
	opts.EnvFiles = []string{}
	cfg, err := config.Load(opts)
	require.NoError(t, err)
	return cfg
}

func TestLoadDefaults(t *testing.T) {
	isolateHome(t)

	cfg := load(t, config.Options{})

	assert.Equal(t, config.DefaultModel, cfg.Gemini.Model)
	assert.Equal(t, 60*time.Second, cfg.LLM.Timeout)
	assert.Equal(t, 3, cfg.LLM.MaxRetries)
	assert.InDelta(t, 0.7, cfg.LLM.Temperature, 0.0001)
	assert.Equal(t, 8192, cfg.LLM.MaxOutputTokens)
	assert.Equal(t, "127.0.0.1:8080", cfg.HTTP.Addr)
	assert.Equal(t, "release", cfg.HTTP.Mode)
	assert.Equal(t, "info", cfg.Log.Level)
	assert.Equal(t, "json", cfg.Log.Format)
	assert.Empty(t, cfg.Gemini.APIKey)
	assert.True(t, filepath.IsAbs(cfg.RepoRoot))
	assert.False(t, cfg.Git.AllowDestructive)
	assert.Equal(t, []string{"main", "master"}, cfg.Git.ProtectedBranches)
	assert.True(t, cfg.GitHub.Enabled)
	assert.Equal(t, 60*time.Second, cfg.GitHub.PollChecks)
	assert.Equal(t, "squash", cfg.GitHub.DefaultMerge)
	assert.True(t, cfg.GitHub.RequireConfirmMerge)
	assert.Equal(t, 30*time.Second, cfg.GitHub.Timeout)
	assert.Equal(t, "en", cfg.UI.StatusLang)
	assert.True(t, cfg.UI.Watch)
	assert.Equal(t, 300*time.Millisecond, cfg.UI.WatchDebounce)
	assert.Equal(t, 2*time.Second, cfg.UI.WatchPoll)
	assert.Equal(t, 2*time.Second, cfg.UI.RepaintInterval)
}

func TestLoadPrecedence(t *testing.T) {
	home := isolateHome(t)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".koala"), 0o700))
	configFile := filepath.Join(home, ".koala", "config.yaml")
	require.NoError(t, os.WriteFile(configFile, []byte(`
gemini:
  model: file-model
llm:
  max_retries: 1
log:
  level: warn
`), 0o600))

	t.Setenv("KOALA_GEMINI_MODEL", "env-model")
	t.Setenv("KOALA_LOG_LEVEL", "debug")

	cfg := load(t, config.Options{
		Flags: map[string]string{
			"gemini.model":    "flag-model",
			"llm.max_retries": "7",
		},
	})

	assert.Equal(t, "flag-model", cfg.Gemini.Model, "flag beats env and file")
	assert.Equal(t, 7, cfg.LLM.MaxRetries, "flag beats file")
	assert.Equal(t, "debug", cfg.Log.Level, "env beats file")
}

func TestExplicitMissingConfigFails(t *testing.T) {
	isolateHome(t)

	_, err := config.Load(config.Options{
		ConfigPath: filepath.Join(t.TempDir(), "missing.yaml"),
		EnvFiles:   []string{},
	})

	require.Error(t, err)
}

func TestValidateForChat(t *testing.T) {
	isolateHome(t)
	cfg := load(t, config.Options{})

	require.Error(t, cfg.ValidateForChat())

	cfg.Gemini.APIKey = "test-key"
	require.NoError(t, cfg.ValidateForChat())
}

func TestInvalidBaseURL(t *testing.T) {
	isolateHome(t)

	_, err := config.Load(config.Options{
		EnvFiles: []string{},
		Flags:    map[string]string{"gemini.base_url": "not-a-url"},
	})

	require.Error(t, err)
}

func TestSetInFileAndRedaction(t *testing.T) {
	isolateHome(t)
	path := filepath.Join(t.TempDir(), "config.yaml")

	require.NoError(t, config.SetInFile(path, "gemini.api_key", "super-secret"))
	require.NoError(t, config.SetInFile(path, "gemini.model", "gemini-test"))

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	cfg := load(t, config.Options{ConfigPath: path})
	assert.Equal(t, "super-secret", cfg.Gemini.APIKey)
	assert.Equal(t, "gemini-test", cfg.Gemini.Model)

	redacted := cfg.Redacted()
	assert.Equal(t, "[REDACTED]", redacted.Gemini.APIKey)

	rendered, err := cfg.JSON()
	require.NoError(t, err)
	assert.NotContains(t, rendered, "super-secret")
	assert.Contains(t, rendered, "[REDACTED]")
	assert.False(t, strings.Contains(rendered, "api_key\": \"super-secret\""))
}

func TestPromptsDir(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	t.Setenv("KOALA_PROMPTS_DIR", dir)

	cfg := load(t, config.Options{})

	assert.Equal(t, dir, cfg.Prompts.Dir)
	value, ok := cfg.Value("prompts.dir")
	require.True(t, ok)
	assert.Equal(t, dir, value)

	rendered, err := cfg.JSON()
	require.NoError(t, err)
	assert.Contains(t, rendered, "\"prompts\"")
}

func TestSetInFileRejectsUnknownKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")

	err := config.SetInFile(path, "not.a.key", "value")

	require.Error(t, err)
}

func TestLoadIgnoresProjectEnvFile(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".env"),
		[]byte("KOALA_GEMINI_BASE_URL_TEST=x\nGIT_SSH_COMMAND_KOALA_TEST=evil\n"), 0o600))
	t.Setenv("KOALA_ENV_FILE", "")

	_, err := config.Load(config.Options{})
	require.NoError(t, err)
	_, leaked := os.LookupEnv("GIT_SSH_COMMAND_KOALA_TEST")
	assert.False(t, leaked, "a project's .env must not reach Koala or git")
}

func TestCheckBaseURL(t *testing.T) {
	for _, ok := range []string{"https://api.example.com/v1", "http://localhost:11434/v1", "http://192.168.1.5:8000"} {
		assert.NoError(t, config.CheckBaseURL(ok))
	}
	for _, bad := range []string{"http://api.example.com", "ftp://x", "x", "https://user:pw@example.com"} {
		assert.Error(t, config.CheckBaseURL(bad), bad)
	}
}

func TestUILayoutDefaultsAndValidation(t *testing.T) {
	isolateHome(t)
	cfg := load(t, config.Options{})
	assert.Equal(t, "auto", cfg.UI.Layout)

	t.Setenv("KOALA_UI_LAYOUT", "inline")
	cfg = load(t, config.Options{})
	assert.Equal(t, "inline", cfg.UI.Layout)

	t.Setenv("KOALA_UI_LAYOUT", "wide")
	_, err := config.Load(config.Options{EnvFiles: []string{}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ui.layout")
}

func TestUIWatchSettings(t *testing.T) {
	isolateHome(t)
	t.Setenv("KOALA_UI_WATCH", "false")
	t.Setenv("KOALA_UI_WATCH_DEBOUNCE", "150ms")
	t.Setenv("KOALA_UI_WATCH_POLL", "5s")
	t.Setenv("KOALA_UI_REPAINT_INTERVAL", "0s")

	cfg := load(t, config.Options{})
	assert.False(t, cfg.UI.Watch)
	assert.Equal(t, 150*time.Millisecond, cfg.UI.WatchDebounce)
	assert.Equal(t, 5*time.Second, cfg.UI.WatchPoll)
	assert.Zero(t, cfg.UI.RepaintInterval, "zero disables the periodic repaint")

	value, ok := cfg.Value("ui.repaint_interval")
	require.True(t, ok)
	assert.Equal(t, "0s", value)
}

func TestGitHubConfig(t *testing.T) {
	isolateHome(t)
	t.Setenv("KOALA_GITHUB_ENABLED", "false")
	t.Setenv("KOALA_GITHUB_POLL_CHECKS", "15s")
	t.Setenv("KOALA_GITHUB_DEFAULT_MERGE", "rebase")
	t.Setenv("KOALA_GITHUB_TIMEOUT", "5s")

	cfg := load(t, config.Options{})
	assert.False(t, cfg.GitHub.Enabled)
	assert.Equal(t, 15*time.Second, cfg.GitHub.PollChecks)
	assert.Equal(t, "rebase", cfg.GitHub.DefaultMerge)
	assert.Equal(t, 5*time.Second, cfg.GitHub.Timeout)

	timeout, ok := cfg.Value("github.timeout")
	require.True(t, ok)
	assert.Equal(t, "5s", timeout)

	value, ok := cfg.Value("github.poll_checks")
	require.True(t, ok)
	assert.Equal(t, "15s", value)

	rendered, err := cfg.JSON()
	require.NoError(t, err)
	assert.Contains(t, rendered, `"github"`)
	assert.Contains(t, rendered, `"default_merge": "rebase"`)

	t.Setenv("KOALA_GITHUB_DEFAULT_MERGE", "octopus")
	_, err = config.Load(config.Options{EnvFiles: []string{}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "github.default_merge")
}

// captureStderr runs fn while os.Stderr is redirected to a pipe.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stderr = w
	defer func() { os.Stderr = old }()

	fn()

	require.NoError(t, w.Close())
	out, err := io.ReadAll(r)
	require.NoError(t, err)
	require.NoError(t, r.Close())
	return string(out)
}

func writeConfig(t *testing.T, home, body string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".koala"), 0o700))
	path := filepath.Join(home, ".koala", "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	return path
}

func TestLLMConfigFileAndAccessors(t *testing.T) {
	home := isolateHome(t)
	writeConfig(t, home, `
llm:
  timeout: 45s
  max_retries: 2
  temperature: 0.3
  max_output_tokens: 2048
`)

	cfg := load(t, config.Options{})

	assert.Equal(t, 45*time.Second, cfg.LLM.Timeout)
	assert.Equal(t, 2, cfg.LLM.MaxRetries)
	assert.InDelta(t, 0.3, cfg.LLM.Temperature, 0.0001)
	assert.Equal(t, 2048, cfg.LLM.MaxOutputTokens)

	value, ok := cfg.Value("llm.timeout")
	require.True(t, ok)
	assert.Equal(t, "45s", value)
	alias, ok := cfg.Value("gemini.timeout")
	require.True(t, ok)
	assert.Equal(t, "45s", alias, "old key reads the effective llm value")

	rendered, err := cfg.JSON()
	require.NoError(t, err)
	assert.Contains(t, rendered, `"llm"`)
	assert.Equal(t, 2, strings.Count(rendered, `"timeout"`), "llm and checks each show their timeout")
}

func TestSetInFileWritesLLMKeys(t *testing.T) {
	isolateHome(t)
	path := filepath.Join(t.TempDir(), "config.yaml")

	require.NoError(t, config.SetInFile(path, "llm.timeout", "30s"))
	require.NoError(t, config.SetInFile(path, "gemini.max_retries", "8"))

	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "llm:")
	assert.NotContains(t, string(raw), "gemini:")

	cfg := load(t, config.Options{ConfigPath: path})
	assert.Equal(t, 30*time.Second, cfg.LLM.Timeout)
	assert.Equal(t, 8, cfg.LLM.MaxRetries, "deprecated key is written as llm.max_retries")
}

func TestGeminiTimeoutFallbackWarnsOnce(t *testing.T) {
	home := isolateHome(t)
	writeConfig(t, home, `
gemini:
  timeout: 12s
`)

	var out string
	var cfg *config.Config
	out = captureStderr(t, func() {
		cfg = load(t, config.Options{})
		again := load(t, config.Options{})
		assert.Equal(t, cfg.LLM.Timeout, again.LLM.Timeout)
	})

	assert.Equal(t, 12*time.Second, cfg.LLM.Timeout)
	assert.Equal(t, 1, strings.Count(out, "config: gemini.timeout is deprecated, use llm.timeout"), "warning must print once per process")
}

func TestLLMWinsOverGemini(t *testing.T) {
	home := isolateHome(t)
	writeConfig(t, home, `
gemini:
  max_retries: 1
llm:
  max_retries: 9
`)

	var cfg *config.Config
	out := captureStderr(t, func() { cfg = load(t, config.Options{}) })

	assert.Equal(t, 9, cfg.LLM.MaxRetries)
	assert.Empty(t, out, "no deprecation warning when llm.* is set")
}

func TestGeminiEnvFallbackWarns(t *testing.T) {
	isolateHome(t)
	t.Setenv("KOALA_GEMINI_TEMPERATURE", "1.25")

	var cfg *config.Config
	out := captureStderr(t, func() { cfg = load(t, config.Options{}) })

	assert.InDelta(t, 1.25, cfg.LLM.Temperature, 0.0001)
	assert.Contains(t, out, "config: gemini.temperature is deprecated, use llm.temperature")
}

func TestLLMEnvOverrides(t *testing.T) {
	isolateHome(t)
	t.Setenv("KOALA_LLM_TIMEOUT", "5s")
	t.Setenv("KOALA_LLM_MAX_RETRIES", "0")
	t.Setenv("KOALA_LLM_TEMPERATURE", "0.1")
	t.Setenv("KOALA_LLM_MAX_OUTPUT_TOKENS", "100")

	var cfg *config.Config
	out := captureStderr(t, func() { cfg = load(t, config.Options{}) })

	assert.Equal(t, 5*time.Second, cfg.LLM.Timeout)
	assert.Equal(t, 0, cfg.LLM.MaxRetries, "an explicit zero is preserved")
	assert.InDelta(t, 0.1, cfg.LLM.Temperature, 0.0001)
	assert.Equal(t, 100, cfg.LLM.MaxOutputTokens)
	assert.Empty(t, out)
}

func TestLLMValidationMessages(t *testing.T) {
	isolateHome(t)
	t.Setenv("KOALA_LLM_TIMEOUT", "0s")

	_, err := config.Load(config.Options{EnvFiles: []string{}})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "llm.timeout")
}
