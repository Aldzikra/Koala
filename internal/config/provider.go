package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

// Provider IDs that need special handling.
const (
	Gemini    = "gemini"
	Anthropic = "anthropic"
	Custom    = "custom"
)

// Provider describes a supported AI service.
type Provider struct {
	ID      string
	Name    string
	BaseURL string
	KeyURL  string // where to create a key
	// KeyOptional is set for servers that may run without a key.
	KeyOptional bool
	// AskURL is set when the user supplies or may change the address.
	AskURL bool
	// StreamUsage is set when the server accepts stream_options.
	StreamUsage bool
}

// Providers lists the supported services in menu order. Everything except
// Gemini and Anthropic speaks the OpenAI-compatible API.
var Providers = []Provider{
	{ID: Gemini, Name: "Google Gemini", KeyURL: "https://aistudio.google.com/apikey"},
	{ID: "openai", Name: "OpenAI", BaseURL: "https://api.openai.com/v1", KeyURL: "https://platform.openai.com/api-keys", StreamUsage: true},
	{ID: Anthropic, Name: "Anthropic Claude", BaseURL: "https://api.anthropic.com", KeyURL: "https://platform.claude.com/settings/keys"},
	{ID: "openrouter", Name: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1", KeyURL: "https://openrouter.ai/keys", StreamUsage: true},
	{ID: "groq", Name: "Groq", BaseURL: "https://api.groq.com/openai/v1", KeyURL: "https://console.groq.com/keys", StreamUsage: true},
	{ID: "deepseek", Name: "DeepSeek", BaseURL: "https://api.deepseek.com/v1", KeyURL: "https://platform.deepseek.com/api_keys", StreamUsage: true},
	{ID: "mistral", Name: "Mistral", BaseURL: "https://api.mistral.ai/v1", KeyURL: "https://console.mistral.ai/api-keys"},
	{ID: "xai", Name: "xAI Grok", BaseURL: "https://api.x.ai/v1", KeyURL: "https://console.x.ai", StreamUsage: true},
	{ID: "ollama", Name: "Ollama (local, no key)", BaseURL: "http://localhost:11434/v1", KeyOptional: true, AskURL: true, StreamUsage: true},
	{ID: Custom, Name: "Other OpenAI-compatible server", KeyOptional: true, AskURL: true},
}

// ProviderByID finds a supported provider.
func ProviderByID(id string) (Provider, bool) {
	for _, provider := range Providers {
		if provider.ID == id {
			return provider, true
		}
	}
	return Provider{}, false
}

// ProviderConfig is what is saved per provider.
type ProviderConfig struct {
	APIKey  string `mapstructure:"api_key"`
	Model   string `mapstructure:"model"`
	BaseURL string `mapstructure:"base_url"`
}

// ActiveProvider is the provider in use with its effective settings.
type ActiveProvider struct {
	Provider
	APIKey string
	Model  string
}

// Saved returns the stored settings of a provider.
func (c *Config) Saved(id string) ProviderConfig {
	if id == Gemini {
		return ProviderConfig{APIKey: c.Gemini.APIKey, Model: c.Gemini.Model, BaseURL: c.Gemini.BaseURL}
	}
	return c.Providers[id]
}

// Active resolves the selected provider.
func (c *Config) Active() ActiveProvider {
	provider, _ := ProviderByID(c.Provider)
	saved := c.Saved(c.Provider)
	active := ActiveProvider{Provider: provider, APIKey: saved.APIKey, Model: saved.Model}
	if saved.BaseURL != "" {
		active.BaseURL = saved.BaseURL
	}
	if c.APIKeyOverride != "" {
		active.APIKey = c.APIKeyOverride
	}
	if c.ModelOverride != "" {
		active.Model = c.ModelOverride
	}
	return active
}

// Configured reports whether a provider can be used without asking anything.
func (c *Config) Configured(id string) bool {
	provider, ok := ProviderByID(id)
	saved := c.Saved(id)
	return ok && saved.Model != "" &&
		(saved.APIKey != "" || provider.KeyOptional) &&
		(saved.BaseURL != "" || provider.BaseURL != "" || id == Gemini)
}

// Ready reports whether the active provider can be used without asking.
func (c *Config) Ready() bool {
	active := c.Active()
	return active.Model != "" &&
		(active.APIKey != "" || active.KeyOptional) &&
		(active.BaseURL != "" || active.ID == Gemini)
}

// ProviderKey is the config key of a provider setting.
func ProviderKey(id, field string) string {
	if id == Gemini {
		return Gemini + "." + field
	}
	return "providers." + id + "." + field
}

// KeyFromEnv names the environment variable that overrides the saved key of a
// provider, if any. Generic variables such as OPENAI_API_KEY are not used: they
// may belong to another service behind OPENAI_BASE_URL.
func KeyFromEnv(id string) string {
	names := []string{"KOALA_API_KEY"}
	if id == Gemini {
		names = append(names, APIKeyEnv...)
	}
	for _, name := range names {
		if os.Getenv(name) != "" {
			return name
		}
	}
	return ""
}

// CheckBaseURL accepts https anywhere and plain http only for local addresses,
// so a key never crosses the network unencrypted.
func CheckBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return fmt.Errorf("base_url %q must be an absolute http(s) URL", raw)
	}
	if u.Scheme == "http" && !isLocal(u.Hostname()) {
		return fmt.Errorf("base_url %q must use https", raw)
	}
	return nil
}

func isLocal(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}
