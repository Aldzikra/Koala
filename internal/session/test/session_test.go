package session_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/session"
	"github.com/aldzikra/koala/pkg/utils"
)

func newService(t *testing.T) (*session.Service, session.Store) {
	t.Helper()
	db, err := session.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := session.NewRepository(db)
	return session.NewService(store), store
}

func message(role session.Role, content string) session.Message {
	return session.Message{
		ID:        utils.NewID("msg"),
		Role:      role,
		Content:   content,
		CreatedAt: time.Now().UTC(),
	}
}

func TestOpenAppliesMigrations(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()
	root := t.TempDir()

	sess, ok, err := svc.Lookup(ctx, root)
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Empty(t, sess.ID)

	current, err := svc.Current(ctx, root)
	require.NoError(t, err)
	assert.Equal(t, session.StatusActive, current.Status)
	assert.NotEmpty(t, current.ID)
	assert.True(t, current.StartedAt.After(time.Time{}))

	again, ok, err := svc.Lookup(ctx, root)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, current.ID, again.ID)
}

func TestCurrentIsStableAndIsolatedPerRepo(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()
	firstRoot := t.TempDir()
	secondRoot := t.TempDir()

	first, err := svc.Current(ctx, firstRoot)
	require.NoError(t, err)
	firstAgain, err := svc.Current(ctx, firstRoot)
	require.NoError(t, err)
	second, err := svc.Current(ctx, secondRoot)
	require.NoError(t, err)

	assert.Equal(t, first.ID, firstAgain.ID)
	assert.NotEqual(t, first.ID, second.ID)
}

func TestAppendAndHistory(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()
	current, err := svc.Current(ctx, t.TempDir())
	require.NoError(t, err)

	userMessage := message(session.RoleUser, "halo")
	assistantMessage := message(session.RoleAssistant, "halo juga")
	assistantMessage.InputTokens = 5
	assistantMessage.OutputTokens = 3

	require.NoError(t, svc.Append(ctx, current.ID, userMessage, assistantMessage))

	messages, err := svc.History(ctx, current.ID)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	assert.Equal(t, session.RoleUser, messages[0].Role)
	assert.Equal(t, "halo", messages[0].Content)
	assert.Equal(t, session.RoleAssistant, messages[1].Role)
	assert.Equal(t, 5, messages[1].InputTokens)
	assert.Equal(t, 3, messages[1].OutputTokens)
	assert.Equal(t, current.ID, messages[1].SessionID)
}

func TestSnapshotIncludesMessages(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()
	root := t.TempDir()

	current, err := svc.Current(ctx, root)
	require.NoError(t, err)
	require.NoError(t, svc.Append(ctx, current.ID, message(session.RoleUser, "halo")))

	snapshot, err := svc.Snapshot(ctx, root)
	require.NoError(t, err)
	assert.Equal(t, current.ID, snapshot.Session.ID)
	require.Len(t, snapshot.Messages, 1)
	assert.Equal(t, "halo", snapshot.Messages[0].Content)
}

func TestClearArchivesAndStartsFreshSession(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()
	root := t.TempDir()

	oldSession, err := svc.Current(ctx, root)
	require.NoError(t, err)
	require.NoError(t, svc.Append(ctx, oldSession.ID, message(session.RoleUser, "old")))

	newSession, err := svc.Clear(ctx, root)
	require.NoError(t, err)
	assert.NotEqual(t, oldSession.ID, newSession.ID)
	assert.Equal(t, session.StatusActive, newSession.Status)

	active, err := svc.Current(ctx, root)
	require.NoError(t, err)
	assert.Equal(t, newSession.ID, active.ID)

	fresh, err := svc.History(ctx, newSession.ID)
	require.NoError(t, err)
	assert.Empty(t, fresh)

	archived, err := svc.History(ctx, oldSession.ID)
	require.NoError(t, err)
	require.Len(t, archived, 1, "archived history must remain readable")
	assert.Equal(t, "old", archived[0].Content)
}

func TestClearIsIdempotent(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()
	root := t.TempDir()

	cleared, err := svc.Clear(ctx, root)
	require.NoError(t, err)
	again, err := svc.Clear(ctx, root)
	require.NoError(t, err)

	assert.NotEqual(t, cleared.ID, again.ID)
	active, err := svc.Current(ctx, root)
	require.NoError(t, err)
	assert.Equal(t, again.ID, active.ID)
}

func TestConcurrentCurrentReturnsSingleSession(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()
	root := t.TempDir()

	const workers = 8
	ids := make([]string, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			current, err := svc.Current(ctx, root)
			if err == nil {
				ids[index] = current.ID
			}
		}(i)
	}
	wg.Wait()

	for i := 1; i < workers; i++ {
		assert.Equal(t, ids[0], ids[i])
	}
}

func TestValidationErrors(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()

	_, err := svc.History(ctx, "  ")
	require.Error(t, err)
	var sessionErr *session.Error
	require.ErrorAs(t, err, &sessionErr)
	assert.Equal(t, session.KindValidation, sessionErr.Kind)

	require.Error(t, svc.Append(ctx, "", message(session.RoleUser, "x")))
}
