package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
		"KOALA_LOG_LEVEL", "KOALA_HTTP_ADDR", "KOALA_REPO_ROOT", "KOALA_PROMPTS_DIR", "KOALA_DB_PATH",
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
	assert.Equal(t, "127.0.0.1:8080", cfg.HTTP.Addr)
	assert.Equal(t, "release", cfg.HTTP.Mode)
	assert.Equal(t, "info", cfg.Log.Level)
	assert.Equal(t, "json", cfg.Log.Format)
	assert.Empty(t, cfg.Gemini.APIKey)
	assert.True(t, filepath.IsAbs(cfg.RepoRoot))
	assert.False(t, cfg.Git.AllowDestructive)
	assert.Equal(t, []string{"main", "master"}, cfg.Git.ProtectedBranches)
	assert.Equal(t, "en", cfg.UI.StatusLang)
}

func TestLoadPrecedence(t *testing.T) {
	home := isolateHome(t)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".koala"), 0o700))
	configFile := filepath.Join(home, ".koala", "config.yaml")
	require.NoError(t, os.WriteFile(configFile, []byte(`
gemini:
  model: file-model
  max_retries: 1
log:
  level: warn
`), 0o600))

	t.Setenv("KOALA_GEMINI_MODEL", "env-model")
	t.Setenv("KOALA_LOG_LEVEL", "debug")

	cfg := load(t, config.Options{
		Flags: map[string]string{
			"gemini.model":       "flag-model",
			"gemini.max_retries": "7",
		},
	})

	assert.Equal(t, "flag-model", cfg.Gemini.Model, "flag beats env and file")
	assert.Equal(t, 7, cfg.Gemini.MaxRetries, "flag beats file")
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
