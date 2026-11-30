package session_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/session"
	"github.com/aldzikra/koala/pkg/middleware"
)

func newSessionRouter(t *testing.T) (*gin.Engine, *session.Service) {
	t.Helper()
	svc, _ := newService(t)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware.RequestID())
	session.RegisterRoutes(router.Group("/v1"), session.NewHandler(svc, nil))
	return router, svc
}

func TestHandlerGetCreatesSession(t *testing.T) {
	router, _ := newSessionRouter(t)
	root := t.TempDir()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/session?repo_root="+root, nil)
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)

	var body struct {
		Data struct {
			RepoRoot  string `json:"repo_root"`
			StartedAt string `json:"started_at"`
			Messages  []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		} `json:"data"`
		Meta struct {
			RequestID string `json:"request_id"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, root, body.Data.RepoRoot)
	assert.NotEmpty(t, body.Data.StartedAt)
	assert.Empty(t, body.Data.Messages)
	assert.NotEmpty(t, body.Meta.RequestID)
}

func TestHandlerGetReturnsHistory(t *testing.T) {
	router, svc := newSessionRouter(t)
	ctx := context.Background()
	root := t.TempDir()

	current, err := svc.Current(ctx, root)
	require.NoError(t, err)
	require.NoError(t, svc.Append(ctx, current.ID,
		message(session.RoleUser, "halo"),
		message(session.RoleAssistant, "halo juga"),
	))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/session?repo_root="+root, nil)
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	var body struct {
		Data struct {
			Messages []struct {
				ID        string `json:"id"`
				Role      string `json:"role"`
				Content   string `json:"content"`
				CreatedAt string `json:"created_at"`
			} `json:"messages"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body.Data.Messages, 2)
	assert.Equal(t, "user", body.Data.Messages[0].Role)
	assert.Equal(t, "halo", body.Data.Messages[0].Content)
	assert.Equal(t, "assistant", body.Data.Messages[1].Role)
	assert.NotEmpty(t, body.Data.Messages[0].ID)
	assert.NotEmpty(t, body.Data.Messages[0].CreatedAt)
}

func TestHandlerGetRequiresRepoRoot(t *testing.T) {
	router, _ := newSessionRouter(t)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/session", nil)
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "VALIDATION_ERROR", body.Error.Code)
}

func TestHandlerClearStartsFreshSession(t *testing.T) {
	router, svc := newSessionRouter(t)
	ctx := context.Background()
	root := t.TempDir()

	oldSession, err := svc.Current(ctx, root)
	require.NoError(t, err)
	require.NoError(t, svc.Append(ctx, oldSession.ID, message(session.RoleUser, "old")))

	payload, err := json.Marshal(map[string]string{"repo_root": root})
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/session/clear", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusNoContent, rec.Code)

	active, err := svc.Current(ctx, root)
	require.NoError(t, err)
	assert.NotEqual(t, oldSession.ID, active.ID)

	history, err := svc.History(ctx, active.ID)
	require.NoError(t, err)
	assert.Empty(t, history)

	archived, err := svc.History(ctx, oldSession.ID)
	require.NoError(t, err)
	require.Len(t, archived, 1)
	assert.Equal(t, "old", archived[0].Content)
}

func TestHandlerClearRejectsMissingRepoRoot(t *testing.T) {
	router, _ := newSessionRouter(t)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/session/clear", bytes.NewBufferString("{}"))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
}
