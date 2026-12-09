package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/spf13/viper"
)

const (
	// DefaultModel is the Gemini model used when no override is provided.
	DefaultModel = "gemini-2.5-flash"

	defaultConfigDir  = ".koala"
	defaultConfigName = "config.yaml"

	defaultWatchDebounce = 300 * time.Millisecond
	defaultWatchPoll     = 2 * time.Second
)

// APIKeyEnv lists the environment variables that can hold the API key, in
// order of precedence.
var APIKeyEnv = []string{"KOALA_GEMINI_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY"}

// Config is the effective Koala configuration after merging defaults, the
// config file, environment variables, and command-line flags.
type Config struct {
	// Provider selects the AI service; see Providers.
	Provider  string                    `mapstructure:"provider" json:"provider"`
	Providers map[string]ProviderConfig `mapstructure:"providers" json:"-"`
	// Overrides from flags or KOALA_MODEL / KOALA_API_KEY; never saved.
	ModelOverride  string `mapstructure:"model" json:"-"`
	APIKeyOverride string `mapstructure:"api_key" json:"-"`

	Gemini     GeminiConfig  `mapstructure:"gemini" json:"gemini"`
	LLM        LLMConfig     `mapstructure:"llm" json:"llm"`
	HTTP       HTTPConfig    `mapstructure:"http" json:"http"`
	DB         DBConfig      `mapstructure:"db" json:"db"`
	Log        LogConfig     `mapstructure:"log" json:"log"`
	Prompts    PromptsConfig `mapstructure:"prompts" json:"prompts"`
	Git        GitConfig     `mapstructure:"git" json:"git"`
	GitHub     GitHubConfig  `mapstructure:"github" json:"github"`
	UI         UIConfig      `mapstructure:"ui" json:"ui"`
	RepoRoot   string        `mapstructure:"repo_root" json:"repo_root"`
	ConfigFile string        `mapstructure:"-" json:"-"`
}

// UIConfig holds presentation settings for the interactive terminal.
type UIConfig struct {
	// StatusLang selects the language of the thinking phrases: en, id, or mix.
	StatusLang string `mapstructure:"status_lang" json:"status_lang"`
	// Layout selects auto, split, or inline. Auto uses split on a terminal at
	// least 100 columns wide.
	Layout string `mapstructure:"layout" json:"layout"`
	// Watch keeps the repository status live while the TUI is open.
	Watch bool `mapstructure:"watch" json:"watch"`
	// WatchDebounce is how long the watcher waits for the tree to settle.
	WatchDebounce time.Duration `mapstructure:"watch_debounce" json:"watch_debounce"`
	// WatchPoll is the polling interval used when fsnotify is unavailable.
	WatchPoll time.Duration `mapstructure:"watch_poll" json:"watch_poll"`
}

// GitConfig controls what the advanced git tool may do. Destructive actions
// stay unavailable unless AllowDestructive is explicitly enabled, and branches
// listed in ProtectedBranches cannot be deleted or rewritten.
type GitConfig struct {
	AllowDestructive  bool     `mapstructure:"allow_destructive" json:"allow_destructive"`
	ProtectedBranches []string `mapstructure:"protected_branches" json:"protected_branches"`
}

// GitHubConfig controls the GitHub CLI integration. Koala never stores a
// GitHub token; gh owns authentication.
type GitHubConfig struct {
	// Enabled registers the github_ops tool and starts PR polling.
	Enabled bool `mapstructure:"enabled" json:"enabled"`
	// PollChecks is how often the sidebar refreshes running checks.
	PollChecks time.Duration `mapstructure:"poll_checks" json:"poll_checks"`
	// DefaultMerge is the merge method used when a request omits one.
	DefaultMerge string `mapstructure:"default_merge" json:"default_merge"`
	// RequireConfirmMerge keeps merge, rerun, and comment behind an explicit
	// confirmation even in "allow all" mode.
	RequireConfirmMerge bool `mapstructure:"require_confirm_merge" json:"require_confirm_merge"`
}

// GeminiConfig holds Google AI Studio settings. The timeout and generation
// fields are kept only to read configs written before llm.* existed; new code
// uses LLMConfig.
type GeminiConfig struct {
	APIKey  string `mapstructure:"api_key" json:"-"`
	Model   string `mapstructure:"model" json:"model"`
	BaseURL string `mapstructure:"base_url" json:"base_url"`

	// Deprecated: use llm.timeout and friends. Read as a fallback only.
	Timeout         time.Duration `mapstructure:"timeout" json:"-"`
	MaxRetries      int           `mapstructure:"max_retries" json:"-"`
	Temperature     float32       `mapstructure:"temperature" json:"-"`
	MaxOutputTokens int           `mapstructure:"max_output_tokens" json:"-"`
}

// HTTPConfig holds the core HTTP API settings.
type HTTPConfig struct {
	Addr string `mapstructure:"addr" json:"addr"`
	Mode string `mapstructure:"mode" json:"mode"`
}

// DBConfig holds persistence settings. SQLite is wired in M2.
type DBConfig struct {
	Path string `mapstructure:"path" json:"path"`
}

// LogConfig holds logging settings.
type LogConfig struct {
	Level  string `mapstructure:"level" json:"level"`
	Format string `mapstructure:"format" json:"format"`
}

// PromptsConfig controls system prompt loading.
type PromptsConfig struct {
	// Dir overrides the embedded prompts directory when set.
	Dir string `mapstructure:"dir" json:"dir"`
}

// Options controls how configuration is loaded.
type Options struct {
	// ConfigPath is an explicit config file. When empty, the default
	// ~/.koala/config.yaml is used if it exists.
	ConfigPath string
	// EnvFiles lists dotenv files to load before reading the environment.
	// When nil, the file named by KOALA_ENV_FILE is loaded, if set.
	EnvFiles []string
	// Flags contains fully-qualified config keys mapped to flag values.
	// They are applied last and therefore have the highest priority.
	Flags map[string]string
}

// Load merges configuration sources in this order (lowest to highest
// priority): defaults, config file, environment, flags.
func Load(opts Options) (*Config, error) {
	for _, file := range envFiles(opts.EnvFiles) {
		if err := godotenv.Load(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("load env file %s: %w", file, err)
		}
	}

	v := NewViper()

	path := opts.ConfigPath
	explicit := path != ""
	if path == "" {
		path = DefaultPath()
	}
	v.SetConfigFile(path)

	if err := v.ReadInConfig(); err != nil {
		if explicit || !isNotFound(err) {
			return nil, fmt.Errorf("read config %s: %w", path, err)
		}
	}

	for key, value := range opts.Flags {
		if !IsKnownKey(key) {
			return nil, fmt.Errorf("unknown config key %q", key)
		}
		v.Set(canonicalLLMKey(key), value)
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}
	cfg.ConfigFile = path

	if err := normalize(&cfg); err != nil {
		return nil, err
	}
	cfg.applyLLMSettings(v.IsSet)
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// NewViper returns a Viper instance with defaults and environment bindings.
func NewViper() *viper.Viper {
	v := viper.New()
	v.SetDefault("provider", Gemini)
	v.SetDefault("gemini.base_url", "")
	v.SetDefault("gemini.model", DefaultModel)
	v.SetDefault("http.addr", "127.0.0.1:8080")
	v.SetDefault("http.mode", "release")
	v.SetDefault("db.path", filepath.Join("~", defaultConfigDir, "koala.db"))
	v.SetDefault("log.level", "info")
	v.SetDefault("log.format", "json")
	v.SetDefault("prompts.dir", "")
	v.SetDefault("git.allow_destructive", false)
	v.SetDefault("git.protected_branches", []string{"main", "master"})
	v.SetDefault("github.enabled", true)
	v.SetDefault("github.poll_checks", 60*time.Second)
	v.SetDefault("github.default_merge", "squash")
	v.SetDefault("github.require_confirm_merge", true)
	v.SetDefault("ui.status_lang", "en")
	v.SetDefault("ui.layout", "auto")
	v.SetDefault("ui.watch", true)
	v.SetDefault("ui.watch_debounce", defaultWatchDebounce)
	v.SetDefault("ui.watch_poll", defaultWatchPoll)
	v.SetDefault("repo_root", ".")

	v.SetEnvPrefix("KOALA")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	// Accept the conventional Gemini env vars too, with KOALA_* taking
	// precedence because it is listed first.
	for key, names := range map[string][]string{
		"provider":                     {"KOALA_PROVIDER"},
		"model":                        {"KOALA_MODEL"},
		"api_key":                      {"KOALA_API_KEY"},
		"gemini.api_key":               APIKeyEnv,
		"gemini.base_url":              {"KOALA_GEMINI_BASE_URL"},
		"gemini.model":                 {"KOALA_GEMINI_MODEL", "GEMINI_MODEL"},
		"llm.timeout":                  {"KOALA_LLM_TIMEOUT"},
		"llm.max_retries":              {"KOALA_LLM_MAX_RETRIES"},
		"llm.temperature":              {"KOALA_LLM_TEMPERATURE"},
		"llm.max_output_tokens":        {"KOALA_LLM_MAX_OUTPUT_TOKENS"},
		"gemini.timeout":               {"KOALA_GEMINI_TIMEOUT"},
		"gemini.max_retries":           {"KOALA_GEMINI_MAX_RETRIES"},
		"gemini.temperature":           {"KOALA_GEMINI_TEMPERATURE"},
		"gemini.max_output_tokens":     {"KOALA_GEMINI_MAX_OUTPUT_TOKENS"},
		"http.addr":                    {"KOALA_HTTP_ADDR"},
		"db.path":                      {"KOALA_DB_PATH"},
		"log.level":                    {"KOALA_LOG_LEVEL"},
		"prompts.dir":                  {"KOALA_PROMPTS_DIR"},
		"repo_root":                    {"KOALA_REPO_ROOT"},
		"github.enabled":               {"KOALA_GITHUB_ENABLED"},
		"github.poll_checks":           {"KOALA_GITHUB_POLL_CHECKS"},
		"github.default_merge":         {"KOALA_GITHUB_DEFAULT_MERGE"},
		"github.require_confirm_merge": {"KOALA_GITHUB_REQUIRE_CONFIRM_MERGE"},
	} {
		// BindEnv only fails for an empty key, which cannot happen here.
		_ = v.BindEnv(append([]string{key}, names...)...)
	}
	return v
}

// DefaultPath returns the default config file location.
func DefaultPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(defaultConfigDir, defaultConfigName)
	}
	return filepath.Join(home, defaultConfigDir, defaultConfigName)
}

// Validate checks configuration invariants that do not depend on secrets.
func (c *Config) Validate() error {
	if strings.TrimSpace(c.Gemini.Model) == "" {
		return errors.New("gemini.model must not be empty")
	}
	if c.Gemini.BaseURL != "" {
		if err := CheckBaseURL(c.Gemini.BaseURL); err != nil {
			return fmt.Errorf("gemini.%w", err)
		}
	}
	if err := c.validateLLM(); err != nil {
		return err
	}
	if err := c.validateGitHub(); err != nil {
		return err
	}
	if _, ok := ProviderByID(c.Provider); !ok {
		return fmt.Errorf("unknown provider %q", c.Provider)
	}
	for id, saved := range c.Providers {
		if saved.BaseURL != "" {
			if err := CheckBaseURL(saved.BaseURL); err != nil {
				return fmt.Errorf("providers.%s.%w", id, err)
			}
		}
	}
	if strings.TrimSpace(c.HTTP.Addr) == "" {
		return errors.New("http.addr must not be empty")
	}
	switch c.HTTP.Mode {
	case "debug", "release", "test":
	default:
		return fmt.Errorf("http.mode %q must be one of debug, release, test", c.HTTP.Mode)
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("log.level %q must be one of debug, info, warn, error", c.Log.Level)
	}
	switch c.Log.Format {
	case "json", "text":
	default:
		return fmt.Errorf("log.format %q must be one of json, text", c.Log.Format)
	}
	return c.validateUI()
}

func (c *Config) validateUI() error {
	switch c.UI.StatusLang {
	case "en", "id", "mix":
	default:
		return fmt.Errorf("ui.status_lang %q must be one of en, id, mix", c.UI.StatusLang)
	}
	switch c.UI.Layout {
	case "", "auto", "split", "inline":
		return nil
	default:
		return fmt.Errorf("ui.layout %q must be one of auto, split, inline", c.UI.Layout)
	}
}

func (c *Config) validateGitHub() error {
	switch c.GitHub.DefaultMerge {
	case "", "squash", "merge", "rebase":
		return nil
	default:
		return fmt.Errorf("github.default_merge %q must be one of squash, merge, rebase", c.GitHub.DefaultMerge)
	}
}

// ValidateForChat additionally requires credentials for Gemini.
func (c *Config) ValidateForChat() error {
	if err := c.Validate(); err != nil {
		return err
	}
	if !c.Ready() {
		return fmt.Errorf("%s API key, model or address is not set: run 'koala auth'", c.Active().Name)
	}
	return nil
}

// Redacted returns a copy safe to print or log.
func (c Config) Redacted() Config {
	if c.Gemini.APIKey != "" {
		c.Gemini.APIKey = "[REDACTED]"
	}
	return c
}

// JSON renders the redacted configuration as indented JSON with a
// human-readable timeout.
func (c Config) JSON() (string, error) {
	redacted := c.Redacted()
	view := struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Gemini   struct {
			APIKey  string `json:"api_key"`
			Model   string `json:"model"`
			BaseURL string `json:"base_url"`
		} `json:"gemini"`
		LLM struct {
			Timeout         string  `json:"timeout"`
			MaxRetries      int     `json:"max_retries"`
			Temperature     float32 `json:"temperature"`
			MaxOutputTokens int     `json:"max_output_tokens"`
		} `json:"llm"`
		HTTP    HTTPConfig    `json:"http"`
		DB      DBConfig      `json:"db"`
		Log     LogConfig     `json:"log"`
		Prompts PromptsConfig `json:"prompts"`
		Git     GitConfig     `json:"git"`
		GitHub  struct {
			Enabled             bool   `json:"enabled"`
			PollChecks          string `json:"poll_checks"`
			DefaultMerge        string `json:"default_merge"`
			RequireConfirmMerge bool   `json:"require_confirm_merge"`
		} `json:"github"`
		UI       UIConfig `json:"ui"`
		RepoRoot string   `json:"repo_root"`
	}{}
	view.Provider, view.Model = redacted.Provider, redacted.Active().Model
	view.Gemini.APIKey = redacted.Gemini.APIKey
	view.Gemini.Model = redacted.Gemini.Model
	view.Gemini.BaseURL = redacted.Gemini.BaseURL
	view.LLM.Timeout = redacted.LLM.Timeout.String()
	view.LLM.MaxRetries = redacted.LLM.MaxRetries
	view.LLM.Temperature = redacted.LLM.Temperature
	view.LLM.MaxOutputTokens = redacted.LLM.MaxOutputTokens
	view.HTTP = redacted.HTTP
	view.DB = redacted.DB
	view.Log = redacted.Log
	view.Prompts = redacted.Prompts
	view.Git = redacted.Git
	view.GitHub.Enabled = redacted.GitHub.Enabled
	view.GitHub.PollChecks = redacted.GitHub.PollChecks.String()
	view.GitHub.DefaultMerge = redacted.GitHub.DefaultMerge
	view.GitHub.RequireConfirmMerge = redacted.GitHub.RequireConfirmMerge
	view.UI = redacted.UI
	view.RepoRoot = redacted.RepoRoot

	b, err := json.MarshalIndent(view, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode config: %w", err)
	}
	return string(b), nil
}
