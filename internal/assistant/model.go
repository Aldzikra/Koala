package assistant

// Role identifies who produced a message.
type Role string

const (
	// RoleUser is a message from the developer.
	RoleUser Role = "user"
	// RoleAssistant is a message from the model.
	RoleAssistant Role = "assistant"
)

// Usage reports token accounting for a turn.
type Usage struct {
	InputTokens  int
	OutputTokens int
	TotalTokens  int
}

// ChatInput is a request to the assistant service.
type ChatInput struct {
	RepoRoot string
	Message  string
	// Files lists repository-relative files to include as context.
	Files []string
}

// ChatOutput is a completed assistant turn.
type ChatOutput struct {
	MessageID string
	Content   string
	Usage     Usage
}

// EventType identifies a streaming event.
type EventType string

const (
	// EventToken carries a text delta.
	EventToken EventType = "token"
	// EventDone closes a successful stream.
	EventDone EventType = "done"
	// EventError closes a failed stream.
	EventError EventType = "error"
)

// Event is one streamed assistant event.
type Event struct {
	Type      EventType
	Text      string
	MessageID string
	Usage     *Usage
	Err       *Error
}
