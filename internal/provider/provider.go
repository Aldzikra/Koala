// Package provider picks and builds the configured AI provider.
package provider

import (
	"context"
	"sync/atomic"

	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/pkg/anthropic"
	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/llm"
	"github.com/aldzikra/koala/pkg/openai"
)

// New builds the client for the active provider.
func New(ctx context.Context, cfg *config.Config) (llm.Client, error) {
	active := cfg.Active()
	switch active.ID {
	case config.Gemini:
		return gemini.NewClient(ctx, gemini.Config{
			APIKey:          active.APIKey,
			Model:           active.Model,
			BaseURL:         active.BaseURL,
			Timeout:         cfg.Gemini.Timeout,
			MaxRetries:      cfg.Gemini.MaxRetries,
			Temperature:     cfg.Gemini.Temperature,
			MaxOutputTokens: cfg.Gemini.MaxOutputTokens,
		})
	case config.Anthropic:
		return anthropic.New(anthropic.Config{
			APIKey:     active.APIKey,
			Model:      active.Model,
			BaseURL:    active.BaseURL,
			MaxRetries: cfg.Gemini.MaxRetries,
		})
	default:
		return openai.New(openai.Config{
			APIKey:      active.APIKey,
			Model:       active.Model,
			BaseURL:     active.BaseURL,
			Timeout:     cfg.Gemini.Timeout,
			MaxRetries:  cfg.Gemini.MaxRetries,
			StreamUsage: active.StreamUsage,
		})
	}
}

// Switch is a client that can be replaced while Koala runs.
type Switch struct{ current atomic.Pointer[llm.Client] }

// NewSwitch starts with client.
func NewSwitch(client llm.Client) *Switch {
	s := &Switch{}
	s.Set(client)
	return s
}

// Set replaces the client; turns already running keep the old one.
func (s *Switch) Set(client llm.Client) { s.current.Store(&client) }

// Chat implements llm.Client.
func (s *Switch) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	return (*s.current.Load()).Chat(ctx, req)
}

// Stream implements llm.Client.
func (s *Switch) Stream(ctx context.Context, req llm.ChatRequest) (<-chan llm.StreamChunk, error) {
	return (*s.current.Load()).Stream(ctx, req)
}

// Models implements llm.Client.
func (s *Switch) Models(ctx context.Context) ([]string, error) {
	return (*s.current.Load()).Models(ctx)
}
