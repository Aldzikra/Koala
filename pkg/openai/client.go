// Package openai talks to any server with an OpenAI-compatible chat API:
// OpenAI itself, OpenRouter, Groq, DeepSeek, Mistral, xAI, Ollama and others.
package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aldzikra/koala/pkg/gemini"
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

type chunk struct {
	Choices []struct {
		Delta struct {
			Content          string            `json:"content"`
			ReasoningContent string            `json:"reasoning_content"`
			ReasoningDetails []json.RawMessage `json:"reasoning_details"`
			ToolCalls        []toolCall        `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
	Error json.RawMessage `json:"error"`
}

// Chat sends a request and waits for the whole answer.
func (c *Client) Chat(ctx context.Context, req gemini.ChatRequest) (gemini.ChatResponse, error) {
	chunks, err := c.Stream(ctx, req)
	if err != nil {
		return gemini.ChatResponse{}, err
	}
	var out gemini.ChatResponse
	var text strings.Builder
	for chunk := range chunks {
		if chunk.Err != nil {
			return gemini.ChatResponse{}, chunk.Err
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
		return gemini.ChatResponse{}, gemini.Classify(ctx.Err())
	}
	out.Content = text.String()
	return out, nil
}

// Stream sends a request and streams the answer. Failed requests are retried
// until something has been emitted.
func (c *Client) Stream(ctx context.Context, req gemini.ChatRequest) (<-chan gemini.StreamChunk, error) {
	body, err := c.body(req)
	if err != nil {
		return nil, err
	}
	out := make(chan gemini.StreamChunk, 8)
	go func() {
		defer close(out)
		for attempt := 0; ; attempt++ {
			emitted, err := c.streamOnce(ctx, body, out)
			if err == nil || ctx.Err() != nil {
				return
			}
			failure := gemini.Classify(err)
			if emitted || !failure.Retryable || attempt >= c.cfg.MaxRetries {
				send(ctx, out, gemini.StreamChunk{Err: failure})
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

func send(ctx context.Context, out chan<- gemini.StreamChunk, chunk gemini.StreamChunk) bool {
	select {
	case out <- chunk:
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *Client) streamOnce(ctx context.Context, body []byte, out chan<- gemini.StreamChunk) (emitted bool, err error) {
	resp, err := c.do(ctx, http.MethodPost, "/chat/completions", body)
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()

	var (
		calls     []toolCall
		usage     *gemini.Usage
		finish    string
		reasoning strings.Builder
		details   []json.RawMessage
	)
	reader := bufio.NewReader(resp.Body)
	done := false
	for !done {
		line, readErr := reader.ReadBytes('\n')
		if data, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("data:")); ok {
			data = bytes.TrimSpace(data)
			if string(data) == "[DONE]" {
				break
			}
			var event chunk
			if err := json.Unmarshal(data, &event); err != nil {
				return emitted, &gemini.Error{Code: gemini.CodeProvider, Message: "the provider sent an unreadable response", Err: err}
			}
			if len(event.Error) > 0 && string(event.Error) != "null" {
				return emitted, gemini.StatusError(http.StatusBadGateway, errorMessage(data), nil)
			}
			if event.Usage != nil {
				usage = &gemini.Usage{
					InputTokens:  event.Usage.PromptTokens,
					OutputTokens: event.Usage.CompletionTokens,
					TotalTokens:  event.Usage.TotalTokens,
				}
			}
			for _, choice := range event.Choices {
				reasoning.WriteString(choice.Delta.ReasoningContent)
				details = append(details, choice.Delta.ReasoningDetails...)
				calls = mergeCalls(calls, choice.Delta.ToolCalls)
				if choice.FinishReason != "" {
					finish = choice.FinishReason
				}
				if choice.Delta.Content != "" {
					emitted = true
					if !send(ctx, out, gemini.StreamChunk{Text: choice.Delta.Content}) {
						return emitted, ctx.Err()
					}
				}
			}
		}
		switch {
		case errors.Is(readErr, io.EOF):
			done = true
		case readErr != nil:
			return emitted, readErr
		}
	}

	// A dropped connection also ends in EOF; without a finish reason the answer,
	// and above all any tool arguments, may be cut short.
	if finish == "" {
		return emitted, &gemini.Error{Code: gemini.CodeProvider, Message: "the response ended early", Retryable: true}
	}
	if finish == "length" && len(calls) > 0 {
		return emitted, &gemini.Error{Code: gemini.CodeProvider, Message: "the model hit its output limit in the middle of a tool call"}
	}
	functionCalls, err := toFunctionCalls(calls, reasoning.String(), details)
	if err != nil {
		return emitted, err
	}
	send(ctx, out, gemini.StreamChunk{FunctionCalls: functionCalls, Usage: usage, FinishReason: finish})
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

// reasoningState is replayed with the tool results; some models refuse to
// continue without it. It travels in ThoughtSignature of the first call.
type reasoningState struct {
	Content string            `json:"reasoning_content,omitempty"`
	Details []json.RawMessage `json:"reasoning_details,omitempty"`
}

func toFunctionCalls(calls []toolCall, reasoning string, details []json.RawMessage) ([]gemini.FunctionCall, error) {
	out := make([]gemini.FunctionCall, 0, len(calls))
	for i, call := range calls {
		args := map[string]any{}
		if raw := strings.TrimSpace(call.Function.Arguments); raw != "" {
			if err := json.Unmarshal([]byte(raw), &args); err != nil {
				return nil, &gemini.Error{Code: gemini.CodeProvider, Message: "the model sent invalid tool arguments", Err: err}
			}
		}
		id := call.ID
		if id == "" {
			id = fmt.Sprintf("call_%d", i)
		}
		converted := gemini.FunctionCall{ID: id, Name: call.Function.Name, Args: args}
		if i == 0 && (reasoning != "" || len(details) > 0) {
			state, err := json.Marshal(reasoningState{Content: reasoning, Details: details})
			if err != nil {
				return nil, err
			}
			converted.ThoughtSignature = state
		}
		out = append(out, converted)
	}
	return out, nil
}

// body builds the request. Temperature and output limits are left to the
// provider: reasoning models reject the former, and the latter has two names.
func (c *Client) body(req gemini.ChatRequest) ([]byte, error) {
	model := req.Model
	if model == "" {
		model = c.cfg.Model
	}
	if model == "" {
		return nil, &gemini.Error{Code: gemini.CodeProvider, Message: "no model selected"}
	}
	var messages []map[string]any
	if req.SystemInstruction != "" {
		messages = append(messages, map[string]any{"role": "system", "content": req.SystemInstruction})
	}
	for _, message := range req.Messages {
		converted, err := toMessages(message)
		if err != nil {
			return nil, err
		}
		messages = append(messages, converted...)
	}
	body := map[string]any{"model": model, "messages": messages, "stream": true}
	if c.cfg.StreamUsage {
		body["stream_options"] = map[string]any{"include_usage": true}
	}
	var tools []map[string]any
	for _, tool := range req.Tools {
		tools = append(tools, map[string]any{"type": "function", "function": map[string]any{
			"name": tool.Name, "description": tool.Description, "parameters": tool.Parameters.JSON(),
		}})
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	return json.Marshal(body)
}

func toMessages(message gemini.Message) ([]map[string]any, error) {
	if len(message.FunctionResponses) > 0 {
		var out []map[string]any
		for _, response := range message.FunctionResponses {
			content, err := json.Marshal(response.Response)
			if err != nil {
				return nil, err
			}
			out = append(out, map[string]any{"role": "tool", "tool_call_id": response.ID, "content": string(content)})
		}
		return out, nil
	}

	role := "user"
	if message.Role == gemini.RoleModel {
		role = "assistant"
	}
	out := map[string]any{"role": role, "content": message.Content}
	var calls []map[string]any
	for i, call := range message.FunctionCalls {
		args := []byte("{}")
		if call.Args != nil {
			var err error
			if args, err = json.Marshal(call.Args); err != nil {
				return nil, err
			}
		}
		calls = append(calls, map[string]any{"id": call.ID, "type": "function",
			"function": map[string]any{"name": call.Name, "arguments": string(args)}})
		if i == 0 && len(call.ThoughtSignature) > 0 {
			var state reasoningState
			if err := json.Unmarshal(call.ThoughtSignature, &state); err == nil {
				if state.Content != "" {
					out["reasoning_content"] = state.Content
				}
				if len(state.Details) > 0 {
					out["reasoning_details"] = state.Details
				}
			}
		}
	}
	if len(calls) > 0 {
		out["tool_calls"] = calls
	}
	return []map[string]any{out}, nil
}

// Models lists the model IDs the key can see.
func (c *Client) Models(ctx context.Context) ([]string, error) {
	resp, err := c.do(ctx, http.MethodGet, "/models", nil)
	if err != nil {
		return nil, gemini.Classify(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxListBytes)).Decode(&list); err != nil {
		return nil, &gemini.Error{Code: gemini.CodeProvider, Message: "the provider sent an unreadable model list", Err: err}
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
		return nil, gemini.StatusError(resp.StatusCode, errorMessage(data), nil)
	}
	return resp, nil
}

// errorMessage understands {"error":{"message":..}}, {"error":".."} and
// {"message":".."}.
func errorMessage(data []byte) string {
	var body struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(data, &body) != nil {
		return ""
	}
	var nested struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body.Error, &nested) == nil && nested.Message != "" {
		return nested.Message
	}
	var text string
	if json.Unmarshal(body.Error, &text) == nil && text != "" {
		return text
	}
	return body.Message
}
