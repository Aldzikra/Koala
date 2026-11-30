package session

import "time"

// Status is the lifecycle state of a session.
type Status string

const (
	// StatusActive marks the single current session for a repository.
	StatusActive Status = "active"
	// StatusArchived marks a session that was cleared.
	StatusArchived Status = "archived"
)

// Role identifies who produced a stored message.
type Role string

const (
	// RoleUser is a message from the developer.
	RoleUser Role = "user"
	// RoleAssistant is a message from the model.
	RoleAssistant Role = "assistant"
)

// Session is one conversation bound to a repository root.
type Session struct {
	ID         string
	RepoRoot   string
	Status     Status
	StartedAt  time.Time
	ArchivedAt *time.Time
}

// Message is one persisted conversation turn.
type Message struct {
	ID           string
	SessionID    string
	Role         Role
	Content      string
	InputTokens  int
	OutputTokens int
	CreatedAt    time.Time
}

// Usage reports token accounting for one assistant message.
type Usage struct {
	InputTokens  int
	OutputTokens int
}

// Snapshot is an active session together with its message history.
type Snapshot struct {
	Session  Session
	Messages []Message
}
