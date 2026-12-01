// Package llm picks and builds the configured AI provider.
package llm

import (
	"context"
	"sync/atomic"

	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/pkg/anthropic"
	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/openai"
)

// Client is what Koala needs from a provider.
type Client interface {
	Chat(ctx context.Context, req gemini.ChatRequest) (gemini.ChatResponse, error)
	Stream(ctx context.Context, req gemini.ChatRequest) (<-chan gemini.StreamChunk, error)
	Models(ctx context.Context) ([]string, error)
}

// New builds the client for the active provider.
func New(ctx context.Context, cfg *config.Config) (Client, error) {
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
type Switch struct{ current atomic.Pointer[Client] }

// NewSwitch starts with client.
func NewSwitch(client Client) *Switch {
	s := &Switch{}
	s.Set(client)
	return s
}

// Set replaces the client; turns already running keep the old one.
func (s *Switch) Set(client Client) { s.current.Store(&client) }

// Chat implements Client.
func (s *Switch) Chat(ctx context.Context, req gemini.ChatRequest) (gemini.ChatResponse, error) {
	return (*s.current.Load()).Chat(ctx, req)
}

// Stream implements Client.
func (s *Switch) Stream(ctx context.Context, req gemini.ChatRequest) (<-chan gemini.StreamChunk, error) {
	return (*s.current.Load()).Stream(ctx, req)
}

// Models implements Client.
func (s *Switch) Models(ctx context.Context) ([]string, error) {
	return (*s.current.Load()).Models(ctx)
}
