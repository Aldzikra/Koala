package assistant

import (
	"context"
	"sync"
)

// MemoryHistory keeps conversation history in memory, keyed by repository
// root. It is intentionally the M1 implementation; M2 replaces it with a
// SQLite-backed session store.
type MemoryHistory struct {
	mu   sync.RWMutex
	data map[string][]Message
}

// NewMemoryHistory creates an empty in-memory history store.
func NewMemoryHistory() *MemoryHistory {
	return &MemoryHistory{data: make(map[string][]Message)}
}

// History returns a copy of the stored messages for repoRoot.
func (m *MemoryHistory) History(ctx context.Context, repoRoot string) ([]Message, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	messages := m.data[repoRoot]
	out := make([]Message, len(messages))
	copy(out, messages)
	return out, nil
}

// Append adds messages to repoRoot's history.
func (m *MemoryHistory) Append(ctx context.Context, repoRoot string, messages ...Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[repoRoot] = append(m.data[repoRoot], messages...)
	return nil
}
