package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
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

// Config is the effective Koala configuration after merging defaults, the
// config file, environment variables, and command-line flags.
type Config struct {
	Gemini     GeminiConfig  `mapstructure:"gemini" json:"gemini"`
	HTTP       HTTPConfig    `mapstructure:"http" json:"http"`
	DB         DBConfig      `mapstructure:"db" json:"db"`
	Log        LogConfig     `mapstructure:"log" json:"log"`
	Prompts    PromptsConfig `mapstructure:"prompts" json:"prompts"`
	RepoRoot   string        `mapstructure:"repo_root" json:"repo_root"`
	ConfigFile string        `mapstructure:"-" json:"-"`
}

// GeminiConfig holds Google AI Studio settings.
type GeminiConfig struct {
	APIKey          string        `mapstructure:"api_key" json:"-"`
	Model           string        `mapstructure:"model" json:"model"`
	BaseURL         string        `mapstructure:"base_url" json:"base_url"`
	Timeout         time.Duration `mapstructure:"timeout" json:"timeout"`
	MaxRetries      int           `mapstructure:"max_retries" json:"max_retries"`
	Temperature     float32       `mapstructure:"temperature" json:"temperature"`
	MaxOutputTokens int           `mapstructure:"max_output_tokens" json:"max_output_tokens"`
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
	// When nil, ".env" is loaded when present.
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
		v.Set(key, value)
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}
	cfg.ConfigFile = path

	if err := normalize(&cfg); err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// NewViper returns a Viper instance with defaults and environment bindings.
func NewViper() *viper.Viper {
	v := viper.New()
	v.SetDefault("gemini.base_url", "")
	v.SetDefault("gemini.model", DefaultModel)
	v.SetDefault("gemini.timeout", "60s")
	v.SetDefault("gemini.max_retries", 3)
	v.SetDefault("gemini.temperature", 0.7)
	v.SetDefault("gemini.max_output_tokens", 8192)
	v.SetDefault("http.addr", "127.0.0.1:8080")
	v.SetDefault("http.mode", "release")
	v.SetDefault("db.path", filepath.Join("~", defaultConfigDir, "koala.db"))
	v.SetDefault("log.level", "info")
	v.SetDefault("log.format", "json")
	v.SetDefault("prompts.dir", "")
	v.SetDefault("repo_root", ".")

	v.SetEnvPrefix("KOALA")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	// Accept the conventional Gemini env vars too, with KOALA_* taking
	// precedence because it is listed first.
	for key, names := range map[string][]string{
		"gemini.api_key":  {"KOALA_GEMINI_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY"},
		"gemini.base_url": {"KOALA_GEMINI_BASE_URL"},
		"gemini.model":    {"KOALA_GEMINI_MODEL", "GEMINI_MODEL"},
		"http.addr":       {"KOALA_HTTP_ADDR"},
		"db.path":         {"KOALA_DB_PATH"},
		"log.level":       {"KOALA_LOG_LEVEL"},
		"prompts.dir":     {"KOALA_PROMPTS_DIR"},
		"repo_root":       {"KOALA_REPO_ROOT"},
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
		u, err := url.Parse(c.Gemini.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("gemini.base_url %q must be an absolute http(s) URL", c.Gemini.BaseURL)
		}
	}
	if c.Gemini.Timeout <= 0 {
		return errors.New("gemini.timeout must be greater than zero")
	}
	if c.Gemini.MaxRetries < 0 {
		return errors.New("gemini.max_retries must not be negative")
	}
	if c.Gemini.Temperature < 0 || c.Gemini.Temperature > 2 {
		return errors.New("gemini.temperature must be between 0 and 2")
	}
	if c.Gemini.MaxOutputTokens <= 0 {
		return errors.New("gemini.max_output_tokens must be greater than zero")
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
	return nil
}

// ValidateForChat additionally requires credentials for Gemini.
func (c *Config) ValidateForChat() error {
	if err := c.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(c.Gemini.APIKey) == "" {
		return errors.New("gemini API key is required: set GEMINI_API_KEY or KOALA_GEMINI_API_KEY")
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
	view := struct {
		Gemini struct {
			APIKey          string  `json:"api_key"`
			Model           string  `json:"model"`
			BaseURL         string  `json:"base_url"`
			Timeout         string  `json:"timeout"`
			MaxRetries      int     `json:"max_retries"`
			Temperature     float32 `json:"temperature"`
			MaxOutputTokens int     `json:"max_output_tokens"`
		} `json:"gemini"`
		HTTP     HTTPConfig    `json:"http"`
		DB       DBConfig      `json:"db"`
		Log      LogConfig     `json:"log"`
		Prompts  PromptsConfig `json:"prompts"`
		RepoRoot string        `json:"repo_root"`
	}{}
	redacted := c.Redacted()
	view.Gemini.APIKey = redacted.Gemini.APIKey
	view.Gemini.Model = redacted.Gemini.Model
	view.Gemini.BaseURL = redacted.Gemini.BaseURL
	view.Gemini.Timeout = redacted.Gemini.Timeout.String()
	view.Gemini.MaxRetries = redacted.Gemini.MaxRetries
	view.Gemini.Temperature = redacted.Gemini.Temperature
	view.Gemini.MaxOutputTokens = redacted.Gemini.MaxOutputTokens
	view.HTTP = redacted.HTTP
	view.DB = redacted.DB
	view.Log = redacted.Log
	view.Prompts = redacted.Prompts
	view.RepoRoot = redacted.RepoRoot

	b, err := json.MarshalIndent(view, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode config: %w", err)
	}
	return string(b), nil
}

var knownKeys = map[string]bool{
	"gemini.api_key":           true,
	"gemini.base_url":          true,
	"gemini.model":             true,
	"gemini.timeout":           true,
	"gemini.max_retries":       true,
	"gemini.temperature":       true,
	"gemini.max_output_tokens": true,
	"http.addr":                true,
	"http.mode":                true,
	"db.path":                  true,
	"log.level":                true,
	"log.format":               true,
	"prompts.dir":              true,
	"repo_root":                true,
}

// IsKnownKey reports whether key is a supported configuration key.
func IsKnownKey(key string) bool { return knownKeys[key] }

// Value returns the value for a supported config key.
func (c Config) Value(key string) (any, bool) {
	switch key {
	case "gemini.api_key":
		if c.Gemini.APIKey == "" {
			return "", true
		}
		return "[REDACTED]", true
	case "gemini.base_url":
		return c.Gemini.BaseURL, true
	case "gemini.model":
		return c.Gemini.Model, true
	case "gemini.timeout":
		return c.Gemini.Timeout.String(), true
	case "gemini.max_retries":
		return c.Gemini.MaxRetries, true
	case "gemini.temperature":
		return c.Gemini.Temperature, true
	case "gemini.max_output_tokens":
		return c.Gemini.MaxOutputTokens, true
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

	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil && !isNotFound(err) {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	v.Set(key, value)

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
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

	c.Log.Level = strings.ToLower(strings.TrimSpace(c.Log.Level))
	c.Log.Format = strings.ToLower(strings.TrimSpace(c.Log.Format))
	c.HTTP.Mode = strings.ToLower(strings.TrimSpace(c.HTTP.Mode))
	return nil
}

func envFiles(configured []string) []string {
	if configured == nil {
		return []string{".env"}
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
