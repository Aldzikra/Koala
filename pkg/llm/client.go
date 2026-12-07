package llm

import "context"

// Client is what Koala needs from a provider.
type Client interface {
	Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
	Stream(ctx context.Context, req ChatRequest) (<-chan StreamChunk, error)
	Models(ctx context.Context) ([]string, error)
}
