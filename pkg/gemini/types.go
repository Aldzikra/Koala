// Package gemini wraps the official Google Gen AI SDK for Koala.
package gemini

// Role is a message author understood by Gemini.
type Role string

const (
	// RoleUser is an end-user message.
	RoleUser Role = "user"
	// RoleModel is an assistant/model message.
	RoleModel Role = "model"
)

// Message is one conversation turn.
type Message struct {
	Role    Role
	Content string
}

// ChatRequest describes a single generation request.
type ChatRequest struct {
	Model             string
	SystemInstruction string
	Messages          []Message
	Temperature       *float32
	MaxOutputTokens   int32
}

// Usage reports token accounting.
type Usage struct {
	InputTokens  int
	OutputTokens int
	TotalTokens  int
}

// ChatResponse is a complete non-streaming response.
type ChatResponse struct {
	Content      string
	Usage        Usage
	FinishReason string
}

// StreamChunk is one streamed piece of a response. Err is set when the
// stream fails after it has started.
type StreamChunk struct {
	Text         string
	Usage        *Usage
	FinishReason string
	Err          error
}
