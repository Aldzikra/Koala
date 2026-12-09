// Package openai talks to any server with an OpenAI-compatible chat API:
// OpenAI itself, OpenRouter, Groq, DeepSeek, Mistral, xAI, Ollama and others.
package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aldzikra/koala/pkg/llm"
)

const (
	defaultTimeout = 60 * time.Second
	maxErrorBytes  = 64 << 10
	maxListBytes   = 16 << 20
)

// Config configures the client.
type Config struct {
	APIKey  string // optional for local servers
	Model   string
	BaseURL string // up to and including the version, e.g. https://api.openai.com/v1
	// Timeout bounds the wait for response headers, not the whole stream.
	Timeout        time.Duration
	MaxRetries     int
	RetryBaseDelay time.Duration
	// StreamUsage asks for token counts; not every server accepts the option.
	StreamUsage bool
}

// Client is an OpenAI-compatible chat client.
type Client struct {
	cfg  Config
	http *http.Client
}

// New creates a client. It performs no network calls.
func New(cfg Config) (*Client, error) {
	if cfg.BaseURL == "" {
		return nil, errors.New("openai: base URL is required")
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	if cfg.RetryBaseDelay <= 0 {
		cfg.RetryBaseDelay = time.Second
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = cfg.Timeout
	return &Client{cfg: cfg, http: &http.Client{Transport: transport}}, nil
}

type toolCall struct {
	Index    *int   `json:"index,omitempty"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type streamChoice struct {
	Delta struct {
		Content          string            `json:"content"`
		ReasoningContent string            `json:"reasoning_content"`
		ReasoningDetails []json.RawMessage `json:"reasoning_details"`
		ToolCalls        []toolCall        `json:"tool_calls"`
	} `json:"delta"`
	FinishReason string `json:"finish_reason"`
}

type chunk struct {
	Choices []streamChoice `json:"choices"`
	Usage   *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
	Error json.RawMessage `json:"error"`
}

// Chat sends a request and waits for the whole answer.
func (c *Client) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	chunks, err := c.Stream(ctx, req)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	var out llm.ChatResponse
	var text strings.Builder
	for chunk := range chunks {
		if chunk.Err != nil {
			return llm.ChatResponse{}, chunk.Err
		}
		text.WriteString(chunk.Text)
		out.FunctionCalls = append(out.FunctionCalls, chunk.FunctionCalls...)
		if chunk.Usage != nil {
			out.Usage = *chunk.Usage
		}
		if chunk.FinishReason != "" {
			out.FinishReason = chunk.FinishReason
		}
	}
	if ctx.Err() != nil {
		return llm.ChatResponse{}, llm.Classify(ctx.Err())
	}
	out.Content = text.String()
	return out, nil
}

// Stream sends a request and streams the answer. Failed requests are retried
// until something has been emitted.
func (c *Client) Stream(ctx context.Context, req llm.ChatRequest) (<-chan llm.StreamChunk, error) {
	body, err := c.body(req)
	if err != nil {
		return nil, err
	}
	out := make(chan llm.StreamChunk, 8)
	go func() {
		defer close(out)
		for attempt := 0; ; attempt++ {
			emitted, err := c.streamOnce(ctx, body, out)
			if err == nil || ctx.Err() != nil {
				return
			}
			failure := llm.Classify(err)
			if emitted || !failure.Retryable || attempt >= c.cfg.MaxRetries {
				send(ctx, out, llm.StreamChunk{Err: failure})
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(c.cfg.RetryBaseDelay << min(attempt, 4)):
			}
		}
	}()
	return out, nil
}

func send(ctx context.Context, out chan<- llm.StreamChunk, chunk llm.StreamChunk) bool {
	select {
	case out <- chunk:
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *Client) streamOnce(ctx context.Context, body []byte, out chan<- llm.StreamChunk) (bool, error) {
	resp, err := c.do(ctx, http.MethodPost, "/chat/completions", body)
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()

	state := &streamState{}
	if err := readSSE(ctx, resp.Body, out, state); err != nil {
		return state.emitted, err
	}
	return state.finishStream(ctx, out)
}

// streamState accumulates the parts of one streamed response.
type streamState struct {
	emitted   bool
	calls     []toolCall
	usage     *llm.Usage
	finish    string
	reasoning strings.Builder
	details   []json.RawMessage
}

func readSSE(ctx context.Context, body io.Reader, out chan<- llm.StreamChunk, state *streamState) error {
	reader := bufio.NewReader(body)
	for {
		line, readErr := reader.ReadBytes('\n')
		done, err := state.handleSSELine(ctx, line, out)
		if err != nil {
			return err
		}
		if done || errors.Is(readErr, io.EOF) {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

func (s *streamState) handleSSELine(ctx context.Context, line []byte, out chan<- llm.StreamChunk) (bool, error) {
	data, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("data:"))
	if !ok {
		return false, nil
	}
	data = bytes.TrimSpace(data)
	if string(data) == "[DONE]" {
		return true, nil
	}
	return false, s.handleEvent(ctx, data, out)
}

func (s *streamState) handleEvent(ctx context.Context, data []byte, out chan<- llm.StreamChunk) error {
	var event chunk
	if err := json.Unmarshal(data, &event); err != nil {
		return &llm.Error{Code: llm.CodeProvider, Message: "the provider sent an unreadable response", Err: err}
	}
	if len(event.Error) > 0 && string(event.Error) != "null" {
		return llm.StatusError(http.StatusBadGateway, errorMessage(data), nil)
	}
	if event.Usage != nil {
		s.usage = &llm.Usage{
			InputTokens:  event.Usage.PromptTokens,
			OutputTokens: event.Usage.CompletionTokens,
			TotalTokens:  event.Usage.TotalTokens,
		}
	}
	for _, choice := range event.Choices {
		if err := s.applyChoice(ctx, choice, out); err != nil {
			return err
		}
	}
	return nil
}

func (s *streamState) applyChoice(ctx context.Context, choice streamChoice, out chan<- llm.StreamChunk) error {
	s.reasoning.WriteString(choice.Delta.ReasoningContent)
	s.details = append(s.details, choice.Delta.ReasoningDetails...)
	s.calls = mergeCalls(s.calls, choice.Delta.ToolCalls)
	if choice.FinishReason != "" {
		s.finish = choice.FinishReason
	}
	if choice.Delta.Content == "" {
		return nil
	}
	s.emitted = true
	if !send(ctx, out, llm.StreamChunk{Text: choice.Delta.Content}) {
		return ctx.Err()
	}
	return nil
}

func (s *streamState) finishStream(ctx context.Context, out chan<- llm.StreamChunk) (bool, error) {
	// A dropped connection also ends in EOF; without a finish reason the answer,
	// and above all any tool arguments, may be cut short.
	if s.finish == "" {
		return s.emitted, &llm.Error{Code: llm.CodeProvider, Message: "the response ended early", Retryable: true}
	}
	if s.finish == "length" && len(s.calls) > 0 {
		return s.emitted, &llm.Error{Code: llm.CodeProvider, Message: "the model hit its output limit in the middle of a tool call"}
	}
	functionCalls, err := toFunctionCalls(s.calls, s.reasoning.String(), s.details)
	if err != nil {
		return s.emitted, err
	}
	send(ctx, out, llm.StreamChunk{FunctionCalls: functionCalls, Usage: s.usage, FinishReason: s.finish})
	return true, nil
}

// mergeCalls appends streamed fragments to the tool calls they belong to.
func mergeCalls(calls, fragments []toolCall) []toolCall {
	for _, fragment := range fragments {
		index := len(calls)
		switch {
		case fragment.Index != nil:
			index = *fragment.Index
		case fragment.ID == "" && len(calls) > 0:
			index = len(calls) - 1
		}
		if index < 0 || index > len(calls) {
			index = len(calls)
		}
		if index == len(calls) {
			calls = append(calls, toolCall{})
		}
		call := &calls[index]
		if fragment.ID != "" {
			call.ID = fragment.ID
		}
		if fragment.Function.Name != "" {
			call.Function.Name = fragment.Function.Name
		}
		call.Function.Arguments += fragment.Function.Arguments
	}
	return calls
}

// Models lists the model IDs the key can see.
func (c *Client) Models(ctx context.Context) ([]string, error) {
	resp, err := c.do(ctx, http.MethodGet, "/models", nil)
	if err != nil {
		return nil, llm.Classify(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxListBytes)).Decode(&list); err != nil {
		return nil, &llm.Error{Code: llm.CodeProvider, Message: "the provider sent an unreadable model list", Err: err}
	}
	var out []string
	for _, model := range list.Data {
		out = append(out, model.ID)
	}
	return out, nil
}

func (c *Client) do(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBytes))
		_ = resp.Body.Close()
		return nil, llm.StatusError(resp.StatusCode, errorMessage(data), nil)
	}
	return resp, nil
}
