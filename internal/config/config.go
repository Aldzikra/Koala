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
}

// GitConfig controls what the advanced git tool may do. Destructive actions
// stay unavailable unless AllowDestructive is explicitly enabled, and branches
// listed in ProtectedBranches cannot be deleted or rewritten.
type GitConfig struct {
	AllowDestructive  bool     `mapstructure:"allow_destructive" json:"allow_destructive"`
	ProtectedBranches []string `mapstructure:"protected_branches" json:"protected_branches"`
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
	v.SetDefault("ui.status_lang", "en")
	v.SetDefault("ui.layout", "auto")
	v.SetDefault("repo_root", ".")

	v.SetEnvPrefix("KOALA")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	// Accept the conventional Gemini env vars too, with KOALA_* taking
	// precedence because it is listed first.
	for key, names := range map[string][]string{
		"provider":                 {"KOALA_PROVIDER"},
		"model":                    {"KOALA_MODEL"},
		"api_key":                  {"KOALA_API_KEY"},
		"gemini.api_key":           APIKeyEnv,
		"gemini.base_url":          {"KOALA_GEMINI_BASE_URL"},
		"gemini.model":             {"KOALA_GEMINI_MODEL", "GEMINI_MODEL"},
		"llm.timeout":              {"KOALA_LLM_TIMEOUT"},
		"llm.max_retries":          {"KOALA_LLM_MAX_RETRIES"},
		"llm.temperature":          {"KOALA_LLM_TEMPERATURE"},
		"llm.max_output_tokens":    {"KOALA_LLM_MAX_OUTPUT_TOKENS"},
		"gemini.timeout":           {"KOALA_GEMINI_TIMEOUT"},
		"gemini.max_retries":       {"KOALA_GEMINI_MAX_RETRIES"},
		"gemini.temperature":       {"KOALA_GEMINI_TEMPERATURE"},
		"gemini.max_output_tokens": {"KOALA_GEMINI_MAX_OUTPUT_TOKENS"},
		"http.addr":                {"KOALA_HTTP_ADDR"},
		"db.path":                  {"KOALA_DB_PATH"},
		"log.level":                {"KOALA_LOG_LEVEL"},
		"prompts.dir":              {"KOALA_PROMPTS_DIR"},
		"repo_root":                {"KOALA_REPO_ROOT"},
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
	switch c.UI.StatusLang {
	case "en", "id", "mix":
	default:
		return fmt.Errorf("ui.status_lang %q must be one of en, id, mix", c.UI.StatusLang)
	}
	switch c.UI.Layout {
	case "", "auto", "split", "inline":
	default:
		return fmt.Errorf("ui.layout %q must be one of auto, split, inline", c.UI.Layout)
	}
	return nil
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
		HTTP     HTTPConfig    `json:"http"`
		DB       DBConfig      `json:"db"`
		Log      LogConfig     `json:"log"`
		Prompts  PromptsConfig `json:"prompts"`
		Git      GitConfig     `json:"git"`
		UI       UIConfig      `json:"ui"`
		RepoRoot string        `json:"repo_root"`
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
	view.UI = redacted.UI
	view.RepoRoot = redacted.RepoRoot

	b, err := json.MarshalIndent(view, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode config: %w", err)
	}
	return string(b), nil
}

var knownKeys = map[string]bool{
	"provider":                 true,
	"model":                    true,
	"api_key":                  true,
	"gemini.api_key":           true,
	"gemini.base_url":          true,
	"gemini.model":             true,
	"gemini.timeout":           true,
	"gemini.max_retries":       true,
	"gemini.temperature":       true,
	"gemini.max_output_tokens": true,
	"llm.timeout":              true,
	"llm.max_retries":          true,
	"llm.temperature":          true,
	"llm.max_output_tokens":    true,
	"http.addr":                true,
	"http.mode":                true,
	"db.path":                  true,
	"log.level":                true,
	"log.format":               true,
	"prompts.dir":              true,
	"git.allow_destructive":    true,
	"git.protected_branches":   true,
	"ui.status_lang":           true,
	"ui.layout":                true,
	"repo_root":                true,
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
	if parts := strings.Split(key, "."); len(parts) == 3 && IsKnownKey(key) {
		saved := c.Providers[parts[1]]
		switch parts[2] {
		case "model":
			return saved.Model, true
		case "base_url":
			return saved.BaseURL, true
		}
		if saved.APIKey == "" {
			return "", true
		}
		return "[REDACTED]", true
	}
	switch key {
	case "provider":
		return c.Provider, true
	case "model":
		return c.Active().Model, true
	case "api_key":
		if c.Active().APIKey == "" {
			return "", true
		}
		return "[REDACTED]", true
	case "gemini.api_key":
		if c.Gemini.APIKey == "" {
			return "", true
		}
		return "[REDACTED]", true
	case "gemini.base_url":
		return c.Gemini.BaseURL, true
	case "gemini.model":
		return c.Gemini.Model, true
	case "llm.timeout":
		return c.LLM.Timeout.String(), true
	case "llm.max_retries":
		return c.LLM.MaxRetries, true
	case "llm.temperature":
		return c.LLM.Temperature, true
	case "llm.max_output_tokens":
		return c.LLM.MaxOutputTokens, true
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
	case "git.allow_destructive":
		return c.Git.AllowDestructive, true
	case "git.protected_branches":
		return c.Git.ProtectedBranches, true
	case "ui.status_lang":
		return c.UI.StatusLang, true
	case "ui.layout":
		return c.UI.Layout, true
	case "repo_root":
		return c.RepoRoot, true
	default:
		return nil, false
	}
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

func normalize(c *Config) error {
	c.RepoRoot = expandHome(strings.TrimSpace(c.RepoRoot))
	if c.RepoRoot == "" {
		c.RepoRoot = "."
	}
	abs, err := filepath.Abs(c.RepoRoot)
	if err != nil {
		return fmt.Errorf("resolve repo root %s: %w", c.RepoRoot, err)
	}
	c.RepoRoot = abs

	c.DB.Path = expandHome(c.DB.Path)

	c.Prompts.Dir = expandHome(strings.TrimSpace(c.Prompts.Dir))
	if c.Prompts.Dir != "" {
		promptsDir, err := filepath.Abs(c.Prompts.Dir)
		if err != nil {
			return fmt.Errorf("resolve prompts dir %s: %w", c.Prompts.Dir, err)
		}
		c.Prompts.Dir = promptsDir
	}

	c.Provider = strings.ToLower(strings.TrimSpace(c.Provider))
	c.Log.Level = strings.ToLower(strings.TrimSpace(c.Log.Level))
	c.Log.Format = strings.ToLower(strings.TrimSpace(c.Log.Format))
	c.HTTP.Mode = strings.ToLower(strings.TrimSpace(c.HTTP.Mode))
	c.UI.StatusLang = strings.ToLower(strings.TrimSpace(c.UI.StatusLang))
	if c.UI.StatusLang == "" {
		c.UI.StatusLang = "en"
	}
	c.UI.Layout = strings.ToLower(strings.TrimSpace(c.UI.Layout))
	if c.UI.Layout == "" {
		c.UI.Layout = "auto"
	}

	protected := make([]string, 0, len(c.Git.ProtectedBranches))
	seen := make(map[string]bool, len(c.Git.ProtectedBranches))
	for _, raw := range c.Git.ProtectedBranches {
		for _, name := range strings.Split(raw, ",") {
			name = strings.TrimSpace(name)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			protected = append(protected, name)
		}
	}
	c.Git.ProtectedBranches = protected
	return nil
}

func envFiles(configured []string) []string {
	if configured == nil {
		// Never ".env" from the working directory: Koala runs inside arbitrary
		// repositories, and their .env could redirect the API key to another
		// server or set variables such as GIT_SSH_COMMAND that git executes.
		if file := os.Getenv("KOALA_ENV_FILE"); file != "" {
			return []string{file}
		}
		return nil
	}
	return configured
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	return path
}

func isNotFound(err error) bool {
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	var notFound viper.ConfigFileNotFoundError
	return errors.As(err, &notFound)
}
