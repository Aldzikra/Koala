// Package anthropic adapts the official Anthropic SDK to Koala's model port.
package anthropic

import (
	"context"
	"errors"
	"strings"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/aldzikra/koala/pkg/llm"
)

const (
	// DefaultBaseURL is the public API.
	DefaultBaseURL = "https://api.anthropic.com"
	// maxTokens leaves room for thinking, which counts as output.
	maxTokens = 32000
)

// Config configures the client.
type Config struct {
	APIKey     string
	Model      string
	BaseURL    string
	MaxRetries int
}

// Client is an Anthropic chat client.
type Client struct {
	sdk   sdk.Client
	model string
}

// New creates a client. It performs no network calls.
func New(cfg Config) (*Client, error) {
	if cfg.APIKey == "" {
		return nil, errors.New("anthropic: API key is required")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	return &Client{
		model: cfg.Model,
		// The base URL is always explicit: the SDK would otherwise honor
		// ANTHROPIC_BASE_URL and send Koala's key wherever that points.
		sdk: sdk.NewClient(
			option.WithoutEnvironmentDefaults(),
			option.WithAPIKey(cfg.APIKey),
			option.WithBaseURL(cfg.BaseURL),
			option.WithMaxRetries(cfg.MaxRetries),
		),
	}, nil
}

// Chat sends a request and waits for the whole answer.
func (c *Client) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	var text strings.Builder
	message, err := c.run(ctx, req, func(delta string) bool { text.WriteString(delta); return true })
	if err != nil {
		return llm.ChatResponse{}, err
	}
	calls, err := toFunctionCalls(message)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	return llm.ChatResponse{
		Content:       text.String(),
		FunctionCalls: calls,
		Usage:         toUsage(message),
		FinishReason:  string(message.StopReason),
	}, nil
}

// Stream sends a request and streams the answer.
func (c *Client) Stream(ctx context.Context, req llm.ChatRequest) (<-chan llm.StreamChunk, error) {
	out := make(chan llm.StreamChunk, 8)
	send := func(chunk llm.StreamChunk) bool {
		select {
		case out <- chunk:
			return true
		case <-ctx.Done():
			return false
		}
	}
	go func() {
		defer close(out)
		message, err := c.run(ctx, req, func(delta string) bool { return send(llm.StreamChunk{Text: delta}) })
		var calls []llm.ToolCall
		if err == nil {
			calls, err = toFunctionCalls(message)
		}
		if err != nil {
			send(llm.StreamChunk{Err: err})
			return
		}
		usage := toUsage(message)
		send(llm.StreamChunk{FunctionCalls: calls, Usage: &usage, FinishReason: string(message.StopReason)})
	}()
	return out, nil
}

func (c *Client) run(ctx context.Context, req llm.ChatRequest, onText func(string) bool) (*sdk.Message, error) {
	params, err := c.params(req)
	if err != nil {
		return nil, err
	}
	stream := c.sdk.Messages.NewStreaming(ctx, params)
	defer func() { _ = stream.Close() }()

	message := sdk.Message{}
	for stream.Next() {
		event := stream.Current()
		if err := message.Accumulate(event); err != nil {
			return nil, &llm.Error{Code: llm.CodeProvider, Message: "Claude sent an unreadable response", Err: err}
		}
		if delta, ok := event.AsAny().(sdk.ContentBlockDeltaEvent); ok {
			if text, ok := delta.Delta.AsAny().(sdk.TextDelta); ok && !onText(text.Text) {
				return nil, llm.Classify(ctx.Err())
			}
		}
	}
	if err := stream.Err(); err != nil {
		return nil, toError(err)
	}
	switch message.StopReason {
	case "":
		return nil, &llm.Error{Code: llm.CodeProvider, Message: "the response ended early", Retryable: true}
	case sdk.StopReasonRefusal:
		return nil, &llm.Error{Code: llm.CodeProvider, Message: "Claude declined this request"}
	}
	return &message, nil
}

// Models lists the model IDs the key can see.
func (c *Client) Models(ctx context.Context) ([]string, error) {
	var out []string
	pager := c.sdk.Models.ListAutoPaging(ctx, sdk.ModelListParams{})
	for pager.Next() {
		out = append(out, pager.Current().ID)
	}
	if err := pager.Err(); err != nil {
		return nil, toError(err)
	}
	return out, nil
}
