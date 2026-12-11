package config

import (
	"encoding/json"
	"fmt"
)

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
		Refactor RefactorConfig `json:"refactor"`
		Checks   checksView     `json:"checks"`
		UI       UIConfig       `json:"ui"`
		Security SecurityConfig `json:"security"`
		Review   ReviewConfig   `json:"review"`
		RepoRoot string         `json:"repo_root"`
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
	view.Prompts, view.Git = redacted.Prompts, redacted.Git
	view.GitHub.Enabled = redacted.GitHub.Enabled
	view.GitHub.PollChecks = redacted.GitHub.PollChecks.String()
	view.GitHub.DefaultMerge = redacted.GitHub.DefaultMerge
	view.GitHub.RequireConfirmMerge = redacted.GitHub.RequireConfirmMerge
	view.Refactor = redacted.Refactor
	view.Checks = redacted.Checks.view()
	view.UI = redacted.UI
	view.Security, view.Review = redacted.Security, redacted.Review
	view.RepoRoot = redacted.RepoRoot

	b, err := json.MarshalIndent(view, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode config: %w", err)
	}
	return string(b), nil
}
