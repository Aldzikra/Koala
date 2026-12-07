package gemini

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/cenkalti/backoff/v4"
	"google.golang.org/genai"

	"github.com/aldzikra/koala/pkg/llm"
)

const (
	// DefaultModel is used when Config.Model is empty.
	DefaultModel = "gemini-2.5-flash"

	defaultTimeout        = 60 * time.Second
	defaultMaxRetries     = 3
	defaultRetryBaseDelay = time.Second
	maxRetryInterval      = 10 * time.Second
)

// Config configures the Gemini client.
type Config struct {
	APIKey          string
	Model           string
	BaseURL         string
	Timeout         time.Duration
	MaxRetries      int
	Temperature     float32
	MaxOutputTokens int
	HTTPClient      *http.Client
	// RetryBaseDelay is exposed for tests; production uses 1s.
	RetryBaseDelay time.Duration
}

// Client is a small adapter around the official Google Gen AI SDK.
type Client struct {
	sdk             *genai.Client
	model           string
	temperature     float32
	maxOutputTokens int32
	maxRetries      int
	retryBaseDelay  time.Duration
}

// NewClient creates a Gemini client. It performs no network calls.
func NewClient(ctx context.Context, cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("gemini: API key is required")
	}
	if cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	if cfg.MaxRetries < 0 {
		cfg.MaxRetries = defaultMaxRetries
	}
	if cfg.MaxOutputTokens < 0 || cfg.MaxOutputTokens > math.MaxInt32 {
		return nil, fmt.Errorf("gemini: max output tokens must be between 0 and %d", math.MaxInt32)
	}
	if cfg.RetryBaseDelay <= 0 {
		cfg.RetryBaseDelay = defaultRetryBaseDelay
	}

	attempts := int32(1) // Koala owns retries; disable the SDK's built-in retry.
	sdk, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:     cfg.APIKey,
		Backend:    genai.BackendGeminiAPI,
		HTTPClient: cfg.HTTPClient,
		HTTPOptions: genai.HTTPOptions{
			BaseURL:    cfg.BaseURL,
			APIVersion: "v1beta",
			Timeout:    &cfg.Timeout,
			RetryOptions: &genai.HTTPRetryOptions{
				Attempts: &attempts,
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("gemini: create client: %w", err)
	}

	return &Client{
		sdk:             sdk,
		model:           cfg.Model,
		temperature:     cfg.Temperature,
		maxOutputTokens: int32(cfg.MaxOutputTokens), //nolint:gosec // checked against math.MaxInt32 above
		maxRetries:      cfg.MaxRetries,
		retryBaseDelay:  cfg.RetryBaseDelay,
	}, nil
}

// Chat sends a non-streaming request.
func (c *Client) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	model, contents, cfg, err := c.prepare(req)
	if err != nil {
		return llm.ChatResponse{}, err
	}

	var out llm.ChatResponse
	op := func() error {
		resp, callErr := c.sdk.Models.GenerateContent(ctx, model, contents, cfg)
		if callErr != nil {
			if !isRetryable(callErr) {
				return backoff.Permanent(callErr)
			}
			return callErr
		}
		if len(resp.Candidates) == 0 {
			if blocked := blockedError(resp); blocked != nil {
				return backoff.Permanent(blocked)
			}
			return backoff.Permanent(&llm.Error{Code: llm.CodeProvider, Message: "Gemini returned no candidates"})
		}
		out = toChatResponse(resp)
		return nil
	}

	if err := backoff.Retry(op, backoff.WithContext(
		backoff.WithMaxRetries(c.newBackoff(), uint64(c.maxRetries)), //nolint:gosec // maxRetries is non-negative
		ctx,
	)); err != nil {
		return llm.ChatResponse{}, classify(err)
	}
	return out, nil
}

// Stream sends a streaming request. Errors after the stream has started are
// delivered as StreamChunk.Err.
func (c *Client) Stream(ctx context.Context, req llm.ChatRequest) (<-chan llm.StreamChunk, error) {
	model, contents, cfg, err := c.prepare(req)
	if err != nil {
		return nil, err
	}

	out := make(chan llm.StreamChunk, 8)
	go func() {
		defer close(out)
		c.streamWithRetry(ctx, model, contents, cfg, out)
	}()
	return out, nil
}

func (c *Client) streamWithRetry(
	ctx context.Context,
	model string,
	contents []*genai.Content,
	cfg *genai.GenerateContentConfig,
	out chan<- llm.StreamChunk,
) {
	b := c.newBackoff()
	attempt := 0

	for {
		emitted, err := c.streamOnce(ctx, model, contents, cfg, out)
		if err == nil {
			return
		}
		if ctx.Err() != nil {
			return
		}
		if emitted || !isRetryable(err) || attempt >= c.maxRetries {
			c.send(ctx, out, llm.StreamChunk{Err: classify(err)})
			return
		}

		wait := b.NextBackOff()
		if wait == backoff.Stop {
			c.send(ctx, out, llm.StreamChunk{Err: classify(err)})
			return
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		attempt++
	}
}

func (c *Client) streamOnce(
	ctx context.Context,
	model string,
	contents []*genai.Content,
	cfg *genai.GenerateContentConfig,
	out chan<- llm.StreamChunk,
) (emitted bool, err error) {
	for resp, iterErr := range c.sdk.Models.GenerateContentStream(ctx, model, contents, cfg) {
		if iterErr != nil {
			return emitted, iterErr
		}
		if resp == nil {
			continue
		}

		text := responseText(resp)
		calls := toFunctionCalls(resp)
		if text != "" || len(calls) > 0 {
			emitted = true
		}
		chunk := llm.StreamChunk{
			Text:          text,
			FunctionCalls: calls,
			Usage:         toUsagePtr(resp),
			FinishReason:  finishReason(resp),
		}
		if chunk.Text == "" && len(calls) == 0 && chunk.Usage == nil && chunk.FinishReason == "" {
			continue
		}
		if !c.send(ctx, out, chunk) {
			return emitted, ctx.Err()
		}
	}
	return emitted, nil
}

func (c *Client) send(ctx context.Context, out chan<- llm.StreamChunk, chunk llm.StreamChunk) bool {
	select {
	case out <- chunk:
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *Client) prepare(req llm.ChatRequest) (string, []*genai.Content, *genai.GenerateContentConfig, error) {
	if len(req.Messages) == 0 {
		return "", nil, nil, &llm.Error{Code: llm.CodeProvider, Message: "messages must not be empty"}
	}

	contents := make([]*genai.Content, 0, len(req.Messages))
	for _, message := range req.Messages {
		parts := toParts(message)
		if len(parts) == 0 {
			continue
		}
		role := genai.Role(genai.RoleUser)
		if message.Role == llm.RoleAssistant {
			role = genai.Role(genai.RoleModel)
		}
		contents = append(contents, genai.NewContentFromParts(parts, role))
	}
	if len(contents) == 0 {
		return "", nil, nil, &llm.Error{Code: llm.CodeProvider, Message: "messages must not be empty"}
	}

	model := req.Model
	if model == "" {
		model = c.model
	}

	temperature := c.temperature
	if req.Temperature != nil {
		temperature = *req.Temperature
	}
	maxOutputTokens := req.MaxOutputTokens
	if maxOutputTokens == 0 {
		maxOutputTokens = c.maxOutputTokens
	}

	cfg := &genai.GenerateContentConfig{
		Temperature:     &temperature,
		MaxOutputTokens: maxOutputTokens,
	}
	if strings.TrimSpace(req.SystemInstruction) != "" {
		cfg.SystemInstruction = genai.NewContentFromText(req.SystemInstruction, genai.RoleUser)
	}
	if len(req.Tools) > 0 {
		cfg.Tools = []*genai.Tool{{FunctionDeclarations: toDeclarations(req.Tools)}}
	}
	return model, contents, cfg, nil
}

func (c *Client) newBackoff() *backoff.ExponentialBackOff {
	b := backoff.NewExponentialBackOff()
	b.InitialInterval = c.retryBaseDelay
	b.MaxInterval = maxRetryInterval
	b.Multiplier = 2
	b.RandomizationFactor = 0.5
	b.Reset()
	return b
}

// Models lists the models that can generate text.
func (c *Client) Models(ctx context.Context) ([]string, error) {
	var out []string
	for model, err := range c.sdk.Models.All(ctx) {
		if err != nil {
			return nil, classify(err)
		}
		for _, action := range model.SupportedActions {
			if action == "generateContent" {
				out = append(out, strings.TrimPrefix(model.Name, "models/"))
				break
			}
		}
	}
	return out, nil
}
