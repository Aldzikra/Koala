package session

import "time"

// GetResponse is the GET /v1/session payload.
type GetResponse struct {
	RepoRoot  string       `json:"repo_root"`
	StartedAt time.Time    `json:"started_at"`
	Messages  []MessageDTO `json:"messages"`
}

// MessageDTO is one message in the public session payload.
type MessageDTO struct {
	ID        string    `json:"id,omitempty"`
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at,omitempty"`
}

// ClearRequest is the POST /v1/session/clear body.
type ClearRequest struct {
	RepoRoot string `json:"repo_root" binding:"required"`
}

func toGetResponse(snapshot Snapshot) GetResponse {
	messages := make([]MessageDTO, 0, len(snapshot.Messages))
	for _, message := range snapshot.Messages {
		messages = append(messages, MessageDTO{
			ID:        message.ID,
			Role:      string(message.Role),
			Content:   message.Content,
			CreatedAt: message.CreatedAt,
		})
	}
	return GetResponse{
		RepoRoot:  snapshot.Session.RepoRoot,
		StartedAt: snapshot.Session.StartedAt,
		Messages:  messages,
	}
}
