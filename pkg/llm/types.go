// Package llm defines Koala's provider-neutral language-model types and errors.
// It depends only on the standard library; every provider adapter converts
// these values to and from its own wire format.
package llm

import "strings"

// Role is a message author understood by every provider.
type Role string

const (
	// RoleUser is an end-user message.
	RoleUser Role = "user"
	// RoleAssistant is an assistant message. The wire value stays "model" for
	// compatibility with Gemini and with history written by older versions.
	RoleAssistant Role = "model"
)

// Message is one conversation turn. FunctionCalls are produced by the model;
// FunctionResponses are sent back as tool results.
type Message struct {
	Role              Role
	Content           string
	FunctionCalls     []ToolCall
	FunctionResponses []ToolResult
}

// ToolCall is a model-requested tool invocation.
type ToolCall struct {
	ID   string
	Name string
	Args map[string]any
	// ThoughtSignature is provider state that must be echoed back unchanged.
	// Gemini uses it for thought signatures; OpenAI and Anthropic store their
	// replay state there too.
	ThoughtSignature []byte
}

// ToolResult is the result of a tool execution sent back to the model.
type ToolResult struct {
	ID       string
	Name     string
	Response map[string]any
}

// Schema types understood by tool declarations.
const (
	SchemaObject  = "OBJECT"
	SchemaString  = "STRING"
	SchemaNumber  = "NUMBER"
	SchemaInteger = "INTEGER"
	SchemaBoolean = "BOOLEAN"
	SchemaArray   = "ARRAY"
)

// Schema describes the JSON shape of a tool argument object.
type Schema struct {
	Type        string
	Description string
	Properties  map[string]*Schema
	Items       *Schema
	Enum        []string
	Required    []string
}

// ToolDeclaration advertises one callable function to the model.
type ToolDeclaration struct {
	Name        string
	Description string
	Parameters  *Schema
}

// ChatRequest describes a single generation request.
type ChatRequest struct {
	Model             string
	SystemInstruction string
	Messages          []Message
	Tools             []ToolDeclaration
	Temperature       *float32
	MaxOutputTokens   int32
}

// Usage reports token accounting.
type Usage struct {
	InputTokens  int
	OutputTokens int
	TotalTokens  int
}

// ChatResponse is a complete non-streaming response. FunctionCalls is set when
// the model requested tool executions instead of a final answer.
type ChatResponse struct {
	Content       string
	FunctionCalls []ToolCall
	Usage         Usage
	FinishReason  string
}

// StreamChunk is one streamed piece of a response. Err is set when the
// stream fails after it has started. FunctionCalls carries tool requests
// emitted by the model during the stream.
type StreamChunk struct {
	Text          string
	FunctionCalls []ToolCall
	Usage         *Usage
	FinishReason  string
	Err           error
}

// JSON renders the schema as standard JSON Schema.
func (s *Schema) JSON() map[string]any {
	out := map[string]any{}
	if s == nil {
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	out["type"] = strings.ToLower(s.Type)
	if s.Description != "" {
		out["description"] = s.Description
	}
	if s.Type == SchemaObject {
		properties := map[string]any{}
		for name, property := range s.Properties {
			properties[name] = property.JSON()
		}
		out["properties"] = properties
	}
	if s.Items != nil {
		out["items"] = s.Items.JSON()
	}
	if len(s.Required) > 0 {
		out["required"] = s.Required
	}
	if len(s.Enum) > 0 {
		out["enum"] = s.Enum
	}
	return out
}
