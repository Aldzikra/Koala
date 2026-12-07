// Package gemini wraps the official Google Gen AI SDK for Koala.
package gemini

import "github.com/aldzikra/koala/pkg/llm"

// Deprecated aliases kept for one refactor commit. Callers should use pkg/llm.
type (
	Role             = llm.Role
	Message          = llm.Message
	FunctionCall     = llm.ToolCall
	FunctionResponse = llm.ToolResult
	Schema           = llm.Schema
	ToolDeclaration  = llm.ToolDeclaration
	ChatRequest      = llm.ChatRequest
	Usage            = llm.Usage
	ChatResponse     = llm.ChatResponse
	StreamChunk      = llm.StreamChunk
)

const (
	// RoleUser is an end-user message.
	RoleUser = llm.RoleUser
	// RoleModel is an assistant/model message.
	RoleModel = llm.RoleAssistant

	SchemaObject  = llm.SchemaObject
	SchemaString  = llm.SchemaString
	SchemaNumber  = llm.SchemaNumber
	SchemaInteger = llm.SchemaInteger
	SchemaBoolean = llm.SchemaBoolean
	SchemaArray   = llm.SchemaArray
)
