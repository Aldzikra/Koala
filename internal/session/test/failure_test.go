package session_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/session"
)

func TestPersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "koala.db")
	root, ctx := t.TempDir(), context.Background()

	db, err := session.Open(path)
	require.NoError(t, err)
	svc := session.NewService(session.NewRepository(db))
	current, err := svc.Current(ctx, root)
	require.NoError(t, err)
	require.NoError(t, svc.Append(ctx, current.ID, message(session.RoleUser, "hi")))
	require.NoError(t, db.Close())

	db, err = session.Open(path)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	history, err := session.NewService(session.NewRepository(db)).History(ctx, current.ID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	assert.Equal(t, "hi", history[0].Content)
}

func TestDatabaseFailuresAreReported(t *testing.T) {
	db, err := session.Open(":memory:")
	require.NoError(t, err)
	require.NoError(t, db.Close())
	svc := session.NewService(session.NewRepository(db))
	root, ctx := t.TempDir(), context.Background()

	_, currentErr := svc.Current(ctx, root)
	_, _, lookupErr := svc.Lookup(ctx, root)
	_, clearErr := svc.Clear(ctx, root)
	_, historyErr := svc.History(ctx, "ses_x")
	for _, failure := range []error{
		currentErr, lookupErr, clearErr, historyErr,
		svc.Append(ctx, "ses_x", message(session.RoleUser, "hi")),
	} {
		var sessionErr *session.Error
		require.ErrorAs(t, failure, &sessionErr)
		assert.Equal(t, session.KindInternal, sessionErr.Kind)
		assert.NotEmpty(t, failure.Error())
		assert.Error(t, errors.Unwrap(failure))
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	session.RegisterRoutes(router.Group("/v1"), session.NewHandler(svc, nil))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/session?repo_root="+root, nil))
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "closed", "internals must not leak")
}
