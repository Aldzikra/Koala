// Package gemini wraps the official Google Gen AI SDK for Koala.
package gemini

import "strings"

// Role is a message author understood by Gemini.
type Role string

const (
	// RoleUser is an end-user message.
	RoleUser Role = "user"
	// RoleModel is an assistant/model message.
	RoleModel Role = "model"
)

// Message is one conversation turn. FunctionCalls are produced by the model;
// FunctionResponses are sent back as tool results.
type Message struct {
	Role              Role
	Content           string
	FunctionCalls     []FunctionCall
	FunctionResponses []FunctionResponse
}

// FunctionCall is a model-requested tool invocation.
type FunctionCall struct {
	ID   string
	Name string
	Args map[string]any
	// ThoughtSignature must be echoed back unchanged; Gemini 3 rejects the
	// follow-up request without it.
	ThoughtSignature []byte
}

// FunctionResponse is the result of a tool execution sent back to the model.
type FunctionResponse struct {
	ID       string
	Name     string
	Response map[string]any
}

// Schema types understood by Gemini function declarations.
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
	FunctionCalls []FunctionCall
	Usage         Usage
	FinishReason  string
}

// StreamChunk is one streamed piece of a response. Err is set when the
// stream fails after it has started. FunctionCalls carries tool requests
// emitted by the model during the stream.
type StreamChunk struct {
	Text          string
	FunctionCalls []FunctionCall
	Usage         *Usage
	FinishReason  string
	Err           error
}

// JSON renders the schema as standard JSON Schema, for other providers.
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
