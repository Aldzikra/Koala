package openai

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/pkg/llm"
)

// reasoningState is replayed with the tool results; some models refuse to
// continue without it. It travels in ThoughtSignature of the first call.
type reasoningState struct {
	Content string            `json:"reasoning_content,omitempty"`
	Details []json.RawMessage `json:"reasoning_details,omitempty"`
}

func toFunctionCalls(calls []toolCall, reasoning string, details []json.RawMessage) ([]llm.ToolCall, error) {
	out := make([]llm.ToolCall, 0, len(calls))
	for i, call := range calls {
		args := map[string]any{}
		if raw := strings.TrimSpace(call.Function.Arguments); raw != "" {
			if err := json.Unmarshal([]byte(raw), &args); err != nil {
				return nil, &llm.Error{Code: llm.CodeProvider, Message: "the model sent invalid tool arguments", Err: err}
			}
		}
		id := call.ID
		if id == "" {
			id = fmt.Sprintf("call_%d", i)
		}
		converted := llm.ToolCall{ID: id, Name: call.Function.Name, Args: args}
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
func (c *Client) body(req llm.ChatRequest) ([]byte, error) {
	model := req.Model
	if model == "" {
		model = c.cfg.Model
	}
	if model == "" {
		return nil, &llm.Error{Code: llm.CodeProvider, Message: "no model selected"}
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

func toMessages(message llm.Message) ([]map[string]any, error) {
	if len(message.FunctionResponses) > 0 {
		return functionResponses(message.FunctionResponses)
	}
	out, err := textMessage(message)
	if err != nil {
		return nil, err
	}
	return []map[string]any{out}, nil
}

func functionResponses(responses []llm.ToolResult) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(responses))
	for _, response := range responses {
		content, err := json.Marshal(response.Response)
		if err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"role": "tool", "tool_call_id": response.ID, "content": string(content)})
	}
	return out, nil
}

func textMessage(message llm.Message) (map[string]any, error) {
	role := "user"
	if message.Role == llm.RoleAssistant {
		role = "assistant"
	}
	out := map[string]any{"role": role, "content": message.Content}
	calls, err := toolCalls(message.FunctionCalls)
	if err != nil {
		return nil, err
	}
	if len(calls) > 0 {
		out["tool_calls"] = calls
	}
	applyReasoning(out, message.FunctionCalls)
	return out, nil
}

func toolCalls(in []llm.ToolCall) ([]map[string]any, error) {
	calls := make([]map[string]any, 0, len(in))
	for _, call := range in {
		args, err := marshalArgs(call.Args)
		if err != nil {
			return nil, err
		}
		calls = append(calls, map[string]any{"id": call.ID, "type": "function",
			"function": map[string]any{"name": call.Name, "arguments": string(args)}})
	}
	return calls, nil
}

func marshalArgs(args map[string]any) ([]byte, error) {
	if args == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(args)
}

func applyReasoning(out map[string]any, calls []llm.ToolCall) {
	if len(calls) == 0 || len(calls[0].ThoughtSignature) == 0 {
		return
	}
	var state reasoningState
	if json.Unmarshal(calls[0].ThoughtSignature, &state) != nil {
		return
	}
	if state.Content != "" {
		out["reasoning_content"] = state.Content
	}
	if len(state.Details) > 0 {
		out["reasoning_details"] = state.Details
	}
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
