package session_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/session"
)

// TestLegacySessionHistoryLoads writes rows exactly as earlier Koala versions
// did (roles "user" and "assistant"), closes the database, and reopens it. The
// phase-3 type rename must not make existing session files unreadable.
func TestLegacySessionHistoryLoads(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.db")
	repoRoot := t.TempDir()

	db, err := session.Open(path)
	require.NoError(t, err)

	const sessionID = "ses_legacy"
	now := time.Now().UTC().UnixMilli()
	_, err = db.ExecContext(ctx, `
		INSERT INTO sessions (id, repo_root, status, started_at)
		VALUES (?, ?, 'active', ?)`, sessionID, repoRoot, now)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `
		INSERT INTO messages (id, session_id, role, content, input_tokens, output_tokens, created_at)
		VALUES
			('msg_1', ?, 'user', 'halo', 0, 0, ?),
			('msg_2', ?, 'assistant', 'halo juga', 5, 3, ?)`,
		sessionID, now, sessionID, now+1)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	reopened, err := session.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reopened.Close() })

	messages, err := session.NewRepository(reopened).Messages(ctx, sessionID)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	assert.Equal(t, session.RoleUser, messages[0].Role)
	assert.Equal(t, session.RoleAssistant, messages[1].Role)
	assert.Equal(t, "assistant", string(session.RoleAssistant))
	assert.Equal(t, "halo juga", messages[1].Content)
	assert.Equal(t, 5, messages[1].InputTokens)
}
