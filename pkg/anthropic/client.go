// Package anthropic adapts the official Anthropic SDK to Koala's model port.
package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"

	"github.com/aldzikra/koala/pkg/gemini"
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
func (c *Client) Chat(ctx context.Context, req gemini.ChatRequest) (gemini.ChatResponse, error) {
	var text strings.Builder
	message, err := c.run(ctx, req, func(delta string) bool { text.WriteString(delta); return true })
	if err != nil {
		return gemini.ChatResponse{}, err
	}
	calls, err := toFunctionCalls(message)
	if err != nil {
		return gemini.ChatResponse{}, err
	}
	return gemini.ChatResponse{
		Content:       text.String(),
		FunctionCalls: calls,
		Usage:         toUsage(message),
		FinishReason:  string(message.StopReason),
	}, nil
}

// Stream sends a request and streams the answer.
func (c *Client) Stream(ctx context.Context, req gemini.ChatRequest) (<-chan gemini.StreamChunk, error) {
	out := make(chan gemini.StreamChunk, 8)
	send := func(chunk gemini.StreamChunk) bool {
		select {
		case out <- chunk:
			return true
		case <-ctx.Done():
			return false
		}
	}
	go func() {
		defer close(out)
		message, err := c.run(ctx, req, func(delta string) bool { return send(gemini.StreamChunk{Text: delta}) })
		var calls []gemini.FunctionCall
		if err == nil {
			calls, err = toFunctionCalls(message)
		}
		if err != nil {
			send(gemini.StreamChunk{Err: err})
			return
		}
		usage := toUsage(message)
		send(gemini.StreamChunk{FunctionCalls: calls, Usage: &usage, FinishReason: string(message.StopReason)})
	}()
	return out, nil
}

func (c *Client) run(ctx context.Context, req gemini.ChatRequest, onText func(string) bool) (*sdk.Message, error) {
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
			return nil, &gemini.Error{Code: gemini.CodeProvider, Message: "Claude sent an unreadable response", Err: err}
		}
		if delta, ok := event.AsAny().(sdk.ContentBlockDeltaEvent); ok {
			if text, ok := delta.Delta.AsAny().(sdk.TextDelta); ok && !onText(text.Text) {
				return nil, gemini.Classify(ctx.Err())
			}
		}
	}
	if err := stream.Err(); err != nil {
		return nil, toError(err)
	}
	switch message.StopReason {
	case "":
		return nil, &gemini.Error{Code: gemini.CodeProvider, Message: "the response ended early", Retryable: true}
	case sdk.StopReasonRefusal:
		return nil, &gemini.Error{Code: gemini.CodeProvider, Message: "Claude declined this request"}
	}
	return &message, nil
}

// params leaves thinking and sampling at each model's default: current models
// reject sampling options and differ in which thinking settings they accept.
func (c *Client) params(req gemini.ChatRequest) (sdk.MessageNewParams, error) {
	model := req.Model
	if model == "" {
		model = c.model
	}
	params := sdk.MessageNewParams{
		Model:        model,
		MaxTokens:    maxTokens,
		CacheControl: sdk.NewCacheControlEphemeralParam(),
	}
	if req.SystemInstruction != "" {
		params.System = []sdk.TextBlockParam{{Text: req.SystemInstruction}}
	}
	for _, tool := range req.Tools {
		schema := sdk.ToolInputSchemaParam{Properties: map[string]any{}}
		if tool.Parameters != nil {
			schema.Properties = tool.Parameters.JSON()["properties"]
			schema.Required = tool.Parameters.Required
		}
		params.Tools = append(params.Tools, sdk.ToolUnionParam{OfTool: &sdk.ToolParam{
			Name:        tool.Name,
			Description: sdk.String(tool.Description),
			InputSchema: schema,
		}})
	}
	for _, message := range req.Messages {
		converted, err := toMessage(message)
		if err != nil {
			return params, err
		}
		params.Messages = append(params.Messages, converted)
	}
	return params, nil
}

func toMessage(message gemini.Message) (sdk.MessageParam, error) {
	// The assistant turn is replayed byte for byte: thinking blocks are signed.
	if len(message.FunctionCalls) > 0 && len(message.FunctionCalls[0].ThoughtSignature) > 0 {
		return param.Override[sdk.MessageParam](json.RawMessage(message.FunctionCalls[0].ThoughtSignature)), nil
	}
	var blocks []sdk.ContentBlockParamUnion
	if message.Content != "" {
		blocks = append(blocks, sdk.NewTextBlock(message.Content))
	}
	for _, response := range message.FunctionResponses {
		content, err := json.Marshal(response.Response)
		if err != nil {
			return sdk.MessageParam{}, err
		}
		blocks = append(blocks, sdk.NewToolResultBlock(response.ID, string(content), response.Response["error"] != nil))
	}
	if message.Role == gemini.RoleModel {
		return sdk.NewAssistantMessage(blocks...), nil
	}
	return sdk.NewUserMessage(blocks...), nil
}

func toFunctionCalls(message *sdk.Message) ([]gemini.FunctionCall, error) {
	var calls []gemini.FunctionCall
	for _, block := range message.Content {
		use, ok := block.AsAny().(sdk.ToolUseBlock)
		if !ok {
			continue
		}
		if message.StopReason == sdk.StopReasonMaxTokens {
			return nil, &gemini.Error{Code: gemini.CodeProvider, Message: "the model hit its output limit in the middle of a tool call"}
		}
		args := map[string]any{}
		if err := json.Unmarshal(use.Input, &args); err != nil {
			return nil, &gemini.Error{Code: gemini.CodeProvider, Message: "the model sent invalid tool arguments", Err: err}
		}
		calls = append(calls, gemini.FunctionCall{ID: use.ID, Name: use.Name, Args: args})
	}
	if len(calls) > 0 {
		raw, err := json.Marshal(message.ToParam())
		if err != nil {
			return nil, err
		}
		calls[0].ThoughtSignature = raw
	}
	return calls, nil
}

func toUsage(message *sdk.Message) gemini.Usage {
	in := int(message.Usage.InputTokens + message.Usage.CacheReadInputTokens + message.Usage.CacheCreationInputTokens)
	out := int(message.Usage.OutputTokens)
	return gemini.Usage{InputTokens: in, OutputTokens: out, TotalTokens: in + out}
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

func toError(err error) error {
	var apiErr *sdk.Error
	if !errors.As(err, &apiErr) {
		return gemini.Classify(err)
	}
	var body struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal([]byte(apiErr.RawJSON()), &body)
	return gemini.StatusError(apiErr.StatusCode, body.Error.Message, err)
}
