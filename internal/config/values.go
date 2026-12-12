package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/viper"
)

var knownKeys = map[string]bool{
	"provider":                     true,
	"model":                        true,
	"api_key":                      true,
	"gemini.api_key":               true,
	"gemini.base_url":              true,
	"gemini.model":                 true,
	"gemini.timeout":               true,
	"gemini.max_retries":           true,
	"gemini.temperature":           true,
	"gemini.max_output_tokens":     true,
	"llm.timeout":                  true,
	"llm.max_retries":              true,
	"llm.temperature":              true,
	"llm.max_output_tokens":        true,
	"http.addr":                    true,
	"http.mode":                    true,
	"db.path":                      true,
	"log.level":                    true,
	"log.format":                   true,
	"prompts.dir":                  true,
	"git.allow_destructive":        true,
	"git.protected_branches":       true,
	"github.enabled":               true,
	"github.poll_checks":           true,
	"github.default_merge":         true,
	"github.require_confirm_merge": true,
	"github.timeout":               true,
	"refactor.limits.file":         true,
	"refactor.limits.function":     true,
	"refactor.limits.complexity":   true,
	"refactor.limits.nesting":      true,
	"refactor.limits.params":       true,
	"checks.test":                  true,
	"checks.lint":                  true,
	"checks.build":                 true,
	"checks.timeout":               true,
	"security.allow_paths":         true,
	"review.signature":             true,
	"ui.status_lang":               true,
	"ui.layout":                    true,
	"ui.watch":                     true,
	"ui.watch_debounce":            true,
	"ui.watch_poll":                true,
	"ui.repaint_interval":          true,
	"repo_root":                    true,
}

// IsKnownKey reports whether key is a supported configuration key.
func IsKnownKey(key string) bool {
	if knownKeys[key] {
		return true
	}
	parts := strings.Split(key, ".")
	if len(parts) != 3 || parts[0] != "providers" {
		return false
	}
	_, ok := ProviderByID(parts[1])
	return ok && (parts[2] == "api_key" || parts[2] == "model" || parts[2] == "base_url")
}

// Value returns the value for a supported config key.
func (c Config) Value(key string) (any, bool) {
	key = canonicalLLMKey(key)
	if value, ok := c.providerValue(key); ok {
		return value, true
	}
	return c.scalarValue(key)
}

func (c Config) providerValue(key string) (any, bool) {
	parts := strings.Split(key, ".")
	if len(parts) != 3 || !IsKnownKey(key) {
		return nil, false
	}
	saved := c.Providers[parts[1]]
	switch parts[2] {
	case "model":
		return saved.Model, true
	case "base_url":
		return saved.BaseURL, true
	default:
		return redacted(saved.APIKey)
	}
}

func (c Config) scalarValue(key string) (any, bool) {
	if value, ok := c.activeValue(key); ok {
		return value, true
	}
	if value, ok := c.llmValue(key); ok {
		return value, true
	}
	if value, ok := c.serverValue(key); ok {
		return value, true
	}
	return c.workspaceValue(key)
}

func (c Config) activeValue(key string) (any, bool) {
	switch key {
	case "provider":
		return c.Provider, true
	case "model":
		return c.Active().Model, true
	case "api_key":
		return redacted(c.Active().APIKey)
	case "gemini.api_key":
		return redacted(c.Gemini.APIKey)
	case "gemini.base_url":
		return c.Gemini.BaseURL, true
	case "gemini.model":
		return c.Gemini.Model, true
	default:
		return nil, false
	}
}

func (c Config) llmValue(key string) (any, bool) {
	switch key {
	case "llm.timeout":
		return c.LLM.Timeout.String(), true
	case "llm.max_retries":
		return c.LLM.MaxRetries, true
	case "llm.temperature":
		return c.LLM.Temperature, true
	case "llm.max_output_tokens":
		return c.LLM.MaxOutputTokens, true
	default:
		return nil, false
	}
}

func (c Config) serverValue(key string) (any, bool) {
	switch key {
	case "http.addr":
		return c.HTTP.Addr, true
	case "http.mode":
		return c.HTTP.Mode, true
	case "db.path":
		return c.DB.Path, true
	case "log.level":
		return c.Log.Level, true
	case "log.format":
		return c.Log.Format, true
	case "prompts.dir":
		return c.Prompts.Dir, true
	default:
		return nil, false
	}
}

func (c Config) workspaceValue(key string) (any, bool) {
	if value, ok := c.gitValue(key); ok {
		return value, true
	}
	if value, ok := c.refactorValue(key); ok {
		return value, true
	}
	return c.uiValue(key)
}

func (c Config) gitValue(key string) (any, bool) {
	switch key {
	case "git.allow_destructive":
		return c.Git.AllowDestructive, true
	case "review.signature":
		return c.Review.Signature, true
	case "security.allow_paths":
		return c.Security.AllowPaths, true
	case "git.protected_branches":
		return c.Git.ProtectedBranches, true
	case "github.enabled":
		return c.GitHub.Enabled, true
	case "github.poll_checks":
		return c.GitHub.PollChecks.String(), true
	case "github.default_merge":
		return c.GitHub.DefaultMerge, true
	case "github.require_confirm_merge":
		return c.GitHub.RequireConfirmMerge, true
	case "github.timeout":
		return c.GitHub.Timeout.String(), true
	default:
		return nil, false
	}
}

func (c Config) refactorValue(key string) (any, bool) {
	switch key {
	case "refactor.limits.file":
		return c.Refactor.Limits.File, true
	case "refactor.limits.function":
		return c.Refactor.Limits.Function, true
	case "refactor.limits.complexity":
		return c.Refactor.Limits.Complexity, true
	case "refactor.limits.nesting":
		return c.Refactor.Limits.Nesting, true
	case "refactor.limits.params":
		return c.Refactor.Limits.Params, true
	case "checks.test":
		return c.Checks.Test, true
	case "checks.lint":
		return c.Checks.Lint, true
	case "checks.build":
		return c.Checks.Build, true
	case "checks.timeout":
		return c.Checks.Timeout.String(), true
	default:
		return nil, false
	}
}

func (c Config) uiValue(key string) (any, bool) {
	switch key {
	case "ui.status_lang":
		return c.UI.StatusLang, true
	case "ui.layout":
		return c.UI.Layout, true
	case "ui.watch":
		return c.UI.Watch, true
	case "ui.watch_debounce":
		return c.UI.WatchDebounce.String(), true
	case "ui.watch_poll":
		return c.UI.WatchPoll.String(), true
	case "ui.repaint_interval":
		return c.UI.RepaintInterval.String(), true
	case "repo_root":
		return c.RepoRoot, true
	default:
		return nil, false
	}
}

func redacted(value string) (any, bool) {
	if value == "" {
		return "", true
	}
	return "[REDACTED]", true
}

// SetInFile writes key=value to the config file, creating it when needed.
func SetInFile(path, key, value string) error {
	if !IsKnownKey(key) {
		return fmt.Errorf("unknown config key %q", key)
	}
	if path == "" {
		path = DefaultPath()
	}
	key = canonicalLLMKey(key)

	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil && !isNotFound(err) {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	v.Set(key, value)

	if key == "model" || key == "api_key" {
		return fmt.Errorf("%s is set per provider: use 'koala model' or 'koala auth'", key)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	// Create it private first so the key is never readable by others.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // operator-chosen config path
	if err != nil {
		return fmt.Errorf("create config %s: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("create config %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("secure config %s: %w", path, err)
	}
	if err := v.WriteConfigAs(path); err != nil {
		return fmt.Errorf("write config %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("secure config %s: %w", path, err)
	}
	return nil
}
