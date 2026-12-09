package anthropic

import (
	"encoding/json"
	"errors"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"

	"github.com/aldzikra/koala/pkg/llm"
)

// params leaves thinking and sampling at each model's default: current models
// reject sampling options and differ in which thinking settings they accept.
func (c *Client) params(req llm.ChatRequest) (sdk.MessageNewParams, error) {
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

func toMessage(message llm.Message) (sdk.MessageParam, error) {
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
	if message.Role == llm.RoleAssistant {
		return sdk.NewAssistantMessage(blocks...), nil
	}
	return sdk.NewUserMessage(blocks...), nil
}

func toFunctionCalls(message *sdk.Message) ([]llm.ToolCall, error) {
	var calls []llm.ToolCall
	for _, block := range message.Content {
		use, ok := block.AsAny().(sdk.ToolUseBlock)
		if !ok {
			continue
		}
		if message.StopReason == sdk.StopReasonMaxTokens {
			return nil, &llm.Error{Code: llm.CodeProvider, Message: "the model hit its output limit in the middle of a tool call"}
		}
		args := map[string]any{}
		if err := json.Unmarshal(use.Input, &args); err != nil {
			return nil, &llm.Error{Code: llm.CodeProvider, Message: "the model sent invalid tool arguments", Err: err}
		}
		calls = append(calls, llm.ToolCall{ID: use.ID, Name: use.Name, Args: args})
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

func toUsage(message *sdk.Message) llm.Usage {
	in := int(message.Usage.InputTokens + message.Usage.CacheReadInputTokens + message.Usage.CacheCreationInputTokens)
	out := int(message.Usage.OutputTokens)
	return llm.Usage{InputTokens: in, OutputTokens: out, TotalTokens: in + out}
}

func toError(err error) error {
	var apiErr *sdk.Error
	if !errors.As(err, &apiErr) {
		return llm.Classify(err)
	}
	var body struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal([]byte(apiErr.RawJSON()), &body)
	return llm.StatusError(apiErr.StatusCode, body.Error.Message, err)
}
