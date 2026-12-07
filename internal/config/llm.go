package config

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

const (
	defaultLLMTimeout         = 60 * time.Second
	defaultLLMMaxRetries      = 3
	defaultLLMTemperature     = float32(0.7)
	defaultLLMMaxOutputTokens = 8192
)

// LLMConfig holds settings shared by every provider.
type LLMConfig struct {
	Timeout         time.Duration `mapstructure:"timeout" json:"timeout"`
	MaxRetries      int           `mapstructure:"max_retries" json:"max_retries"`
	Temperature     float32       `mapstructure:"temperature" json:"temperature"`
	MaxOutputTokens int           `mapstructure:"max_output_tokens" json:"max_output_tokens"`
}

// deprecatedLLMSettings maps the old Gemini-only keys to their replacement.
// They remain accepted as fallbacks when the llm.* key is not set.
var deprecatedLLMSettings = map[string]string{ //nolint:gosec // config key names, not credentials
	"gemini.timeout":           "llm.timeout",
	"gemini.max_retries":       "llm.max_retries",
	"gemini.temperature":       "llm.temperature",
	"gemini.max_output_tokens": "llm.max_output_tokens",
}

func canonicalLLMKey(key string) string {
	if canonical, ok := deprecatedLLMSettings[key]; ok {
		return canonical
	}
	return key
}

var deprecatedWarned sync.Map

func warnDeprecated(key string) {
	if _, loaded := deprecatedWarned.LoadOrStore(key, struct{}{}); loaded {
		return
	}
	fmt.Fprintf(os.Stderr, "config: gemini.%s is deprecated, use llm.%s\n", key, key)
}

// applyLLMSettings fills llm.* from the old gemini.* keys when needed, then
// applies defaults. isSet reports whether a key came from a flag, env var, or
// the config file, so an explicit zero (such as max_retries: 0) is preserved.
func (c *Config) applyLLMSettings(isSet func(string) bool) {
	if isSet("llm.timeout") {
		// Explicit llm.* wins; leave the value as decoded.
	} else if isSet("gemini.timeout") {
		c.LLM.Timeout = c.Gemini.Timeout
		warnDeprecated("timeout")
	} else {
		c.LLM.Timeout = defaultLLMTimeout
	}

	if isSet("llm.max_retries") {
	} else if isSet("gemini.max_retries") {
		c.LLM.MaxRetries = c.Gemini.MaxRetries
		warnDeprecated("max_retries")
	} else {
		c.LLM.MaxRetries = defaultLLMMaxRetries
	}

	if isSet("llm.temperature") {
	} else if isSet("gemini.temperature") {
		c.LLM.Temperature = c.Gemini.Temperature
		warnDeprecated("temperature")
	} else {
		c.LLM.Temperature = defaultLLMTemperature
	}

	if isSet("llm.max_output_tokens") {
	} else if isSet("gemini.max_output_tokens") {
		c.LLM.MaxOutputTokens = c.Gemini.MaxOutputTokens
		warnDeprecated("max_output_tokens")
	} else {
		c.LLM.MaxOutputTokens = defaultLLMMaxOutputTokens
	}
}

func (c *Config) validateLLM() error {
	if c.LLM.Timeout <= 0 {
		return errors.New("llm.timeout must be greater than zero")
	}
	if c.LLM.MaxRetries < 0 {
		return errors.New("llm.max_retries must not be negative")
	}
	if c.LLM.Temperature < 0 || c.LLM.Temperature > 2 {
		return errors.New("llm.temperature must be between 0 and 2")
	}
	if c.LLM.MaxOutputTokens <= 0 {
		return errors.New("llm.max_output_tokens must be greater than zero")
	}
	return nil
}
