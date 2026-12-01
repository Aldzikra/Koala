package assistant

import "encoding/json"

// SendMessageRequest is the POST /v1/session/messages body.
type SendMessageRequest struct {
	RepoRoot     string         `json:"repo_root"`
	Message      string         `json:"message" binding:"required"`
	Stream       bool           `json:"stream"`
	Context      ContextRequest `json:"context"`
	ToolsEnabled bool           `json:"tools_enabled"`
}

// ContextRequest carries optional repository context supplied by the client.
type ContextRequest struct {
	Files          []string `json:"files"`
	IncludeGitDiff bool     `json:"include_git_diff"`
}

// SendMessageResponse is the non-streaming chat response payload.
type SendMessageResponse struct {
	MessageID string        `json:"message_id"`
	Role      string        `json:"role"`
	Content   string        `json:"content"`
	ToolCalls []ToolCallDTO `json:"tool_calls"`
	Usage     UsageDTO      `json:"usage"`
}

// ToolCallDTO is part of the public API contract. M2 never emits tool calls.
type ToolCallDTO struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Args   map[string]any `json:"args"`
	Status string         `json:"status"`
}

// UsageDTO is the public token usage shape.
type UsageDTO struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// TokenEvent is an SSE "token" payload.
type TokenEvent struct {
	Text string `json:"text"`
}

// ToolCallEvent is an SSE "tool_call" payload.
type ToolCallEvent struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

// ToolResultEvent is an SSE "tool_result" payload.
type ToolResultEvent struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Truncated bool   `json:"truncated"`
}

// DoneEvent is an SSE "done" payload.
type DoneEvent struct {
	MessageID string   `json:"message_id"`
	Usage     UsageDTO `json:"usage"`
}

// ErrorEvent is an SSE "error" payload.
type ErrorEvent struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (r SendMessageRequest) toInput() ChatInput {
	return ChatInput{
		RepoRoot: r.RepoRoot,
		Message:  r.Message,
		Files:    r.Context.Files,

		DisableTools: !r.ToolsEnabled,
	}
}

func toResponse(out ChatOutput) SendMessageResponse {
	return SendMessageResponse{
		MessageID: out.MessageID,
		Role:      string(RoleAssistant),
		Content:   out.Content,
		ToolCalls: []ToolCallDTO{},
		Usage:     toUsageDTO(out.Usage),
	}
}

func toUsageDTO(usage Usage) UsageDTO {
	return UsageDTO{InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens}
}
