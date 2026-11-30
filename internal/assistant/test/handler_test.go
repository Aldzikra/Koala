package assistant_test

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

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/middleware"
)

func newTestRouter(t *testing.T, provider assistant.LLMProvider) *gin.Engine {
	t.Helper()
	return newTestRouterWith(t, provider, &fakePrompts{}, &fakeRepo{})
}

func newTestRouterWith(
	t *testing.T,
	provider assistant.LLMProvider,
	prompts *fakePrompts,
	repo *fakeRepo,
) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	logger := testLogger()
	svc := newService(provider, newFakeSessions(), prompts, repo)
	router := gin.New()
	router.Use(middleware.RequestID())
	assistant.RegisterRoutes(router.Group("/v1"), assistant.NewHandler(svc, logger))
	return router
}

func postMessage(t *testing.T, router http.Handler, body any) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/v1/session/messages", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestHandlerNonStreamSuccess(t *testing.T) {
	provider := &mockProvider{
		chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{
				Content: "Halo!",
				Usage:   gemini.Usage{InputTokens: 4, OutputTokens: 2, TotalTokens: 6},
			}, nil
		},
	}
	router := newTestRouter(t, provider)

	rec := postMessage(t, router, map[string]any{
		"repo_root": t.TempDir(),
		"message":   "halo",
	})

	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotEmpty(t, rec.Header().Get("X-Request-ID"))

	var body struct {
		Data struct {
			MessageID string `json:"message_id"`
			Role      string `json:"role"`
			Content   string `json:"content"`
			ToolCalls []any  `json:"tool_calls"`
			Usage     struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		} `json:"data"`
		Meta struct {
			RequestID string `json:"request_id"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "Halo!", body.Data.Content)
	assert.Equal(t, "assistant", body.Data.Role)
	assert.NotEmpty(t, body.Data.MessageID)
	assert.NotNil(t, body.Data.ToolCalls)
	assert.Empty(t, body.Data.ToolCalls)
	assert.Equal(t, 4, body.Data.Usage.InputTokens)
	assert.Equal(t, 2, body.Data.Usage.OutputTokens)
	assert.NotEmpty(t, body.Meta.RequestID)
}

func TestHandlerContextFiles(t *testing.T) {
	provider := &mockProvider{
		chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{Content: "ok"}, nil
		},
	}
	repo := &fakeRepo{files: map[string]repository.FileContent{
		"main.go": {Path: "main.go", Content: "package main"},
	}}
	prompts := &fakePrompts{}
	router := newTestRouterWith(t, provider, prompts, repo)

	rec := postMessage(t, router, map[string]any{
		"repo_root": t.TempDir(),
		"message":   "explain main",
		"context": map[string]any{
			"files": []string{"main.go"},
		},
	})

	require.Equal(t, http.StatusOK, rec.Code)
	files := prompts.last().Files
	require.Len(t, files, 1)
	assert.Equal(t, "main.go", files[0].Path)
	assert.Equal(t, "package main", files[0].Content)
}

func TestHandlerValidationError(t *testing.T) {
	router := newTestRouter(t, &mockProvider{})

	rec := postMessage(t, router, map[string]any{"message": ""})

	require.Equal(t, http.StatusBadRequest, rec.Code)
	var body struct {
		Error struct {
			Code    string            `json:"code"`
			Message string            `json:"message"`
			Details map[string]string `json:"details"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "VALIDATION_ERROR", body.Error.Code)
	assert.Equal(t, "message is required", body.Error.Message)
	assert.Equal(t, "message is required", body.Error.Details["message"])
}

func TestHandlerContextFileValidationError(t *testing.T) {
	router := newTestRouter(t, &mockProvider{})

	rec := postMessage(t, router, map[string]any{
		"repo_root": t.TempDir(),
		"message":   "explain",
		"context":   map[string]any{"files": []string{"missing.go"}},
	})

	require.Equal(t, http.StatusBadRequest, rec.Code)
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "VALIDATION_ERROR", body.Error.Code)
}

func TestHandlerInvalidJSON(t *testing.T) {
	router := newTestRouter(t, &mockProvider{})
	req := httptest.NewRequest(http.MethodPost, "/v1/session/messages", bytes.NewBufferString("{"))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestHandlerProviderErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "provider",
			err:        &gemini.Error{StatusCode: 500, Code: gemini.CodeProvider, Message: "boom"},
			wantStatus: http.StatusBadGateway,
			wantCode:   "PROVIDER_ERROR",
		},
		{
			name:       "rate limited",
			err:        &gemini.Error{StatusCode: 429, Code: gemini.CodeRateLimited, Message: "slow down"},
			wantStatus: http.StatusTooManyRequests,
			wantCode:   "RATE_LIMITED",
		},
		{
			name:       "timeout",
			err:        &gemini.Error{Code: gemini.CodeTimeout, Message: "too slow"},
			wantStatus: http.StatusGatewayTimeout,
			wantCode:   "TIMEOUT",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := &mockProvider{
				chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
					return gemini.ChatResponse{}, tt.err
				},
			}
			router := newTestRouter(t, provider)
			rec := postMessage(t, router, map[string]any{"message": "halo"})

			require.Equal(t, tt.wantStatus, rec.Code)
			var body struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, tt.wantCode, body.Error.Code)
		})
	}
}

func TestHandlerStreamSuccess(t *testing.T) {
	provider := &mockProvider{
		streamFn: func(_ context.Context, _ gemini.ChatRequest) (<-chan gemini.StreamChunk, error) {
			usage := gemini.Usage{InputTokens: 2, OutputTokens: 2}
			return streamChunks(
				gemini.StreamChunk{Text: "Ha"},
				gemini.StreamChunk{Text: "lo"},
				gemini.StreamChunk{Usage: &usage},
			), nil
		},
	}
	router := newTestRouter(t, provider)

	rec := postMessage(t, router, map[string]any{
		"repo_root": t.TempDir(),
		"message":   "halo",
		"stream":    true,
	})

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Header().Get("Content-Type"), "text/event-stream")
	body := rec.Body.String()
	assert.Contains(t, body, "event: token")
	assert.Contains(t, body, `data: {"text":"Ha"}`)
	assert.Contains(t, body, "event: done")
	assert.Contains(t, body, `"output_tokens":2`)
}

func TestHandlerStreamError(t *testing.T) {
	provider := &mockProvider{
		streamFn: func(_ context.Context, _ gemini.ChatRequest) (<-chan gemini.StreamChunk, error) {
			return nil, &gemini.Error{Code: gemini.CodeProvider, Message: "boom"}
		},
	}
	router := newTestRouter(t, provider)

	rec := postMessage(t, router, map[string]any{"message": "halo", "stream": true})

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "event: error")
	assert.Contains(t, body, `"code":"PROVIDER_ERROR"`)
	assert.NotContains(t, body, "event: done")
}
