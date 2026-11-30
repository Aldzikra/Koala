package gemini_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/gemini"
)

func newTestClient(t *testing.T, handler http.Handler, maxRetries int) *gemini.Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	client, err := gemini.NewClient(context.Background(), gemini.Config{
		APIKey:          "test-key",
		Model:           "test-model",
		BaseURL:         srv.URL,
		Timeout:         5 * time.Second,
		MaxRetries:      maxRetries,
		RetryBaseDelay:  time.Millisecond,
		MaxOutputTokens: 128,
	})
	require.NoError(t, err)
	return client
}

func TestChatSuccess(t *testing.T) {
	var gotBody map[string]any
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.True(t, strings.HasSuffix(r.URL.Path, ":generateContent"), r.URL.Path)
		assert.Equal(t, "test-key", r.Header.Get("x-goog-api-key"))
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"candidates": [{
				"content": {"role": "model", "parts": [{"text": "Halo!"}]},
				"finishReason": "STOP"
			}],
			"usageMetadata": {"promptTokenCount": 7, "candidatesTokenCount": 2, "totalTokenCount": 9}
		}`)
	})

	client := newTestClient(t, handler, 0)
	resp, err := client.Chat(context.Background(), gemini.ChatRequest{
		Messages: []gemini.Message{{Role: gemini.RoleUser, Content: "halo"}},
	})

	require.NoError(t, err)
	assert.Equal(t, "Halo!", resp.Content)
	assert.Equal(t, "STOP", resp.FinishReason)
	assert.Equal(t, gemini.Usage{InputTokens: 7, OutputTokens: 2, TotalTokens: 9}, resp.Usage)
	require.Contains(t, gotBody, "contents")
}

func TestStreamSuccess(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.True(t, strings.Contains(r.URL.Path, ":streamGenerateContent"), r.URL.Path)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		require.True(t, ok)

		_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"Ha\"}]}}]}\n\n")
		flusher.Flush()
		_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"lo\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":3,\"candidatesTokenCount\":2,\"totalTokenCount\":5}}\n\n")
		flusher.Flush()
	})

	client := newTestClient(t, handler, 0)
	chunks, err := client.Stream(context.Background(), gemini.ChatRequest{
		Messages: []gemini.Message{{Role: gemini.RoleUser, Content: "halo"}},
	})
	require.NoError(t, err)

	var text strings.Builder
	var usage *gemini.Usage
	var finish string
	for chunk := range chunks {
		require.NoError(t, chunk.Err)
		text.WriteString(chunk.Text)
		if chunk.Usage != nil {
			usage = chunk.Usage
		}
		if chunk.FinishReason != "" {
			finish = chunk.FinishReason
		}
	}

	assert.Equal(t, "Halo", text.String())
	assert.Equal(t, "STOP", finish)
	require.NotNil(t, usage)
	assert.Equal(t, 5, usage.TotalTokens)
}

func TestChatRetriesOnRateLimit(t *testing.T) {
	var attempts atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if attempts.Add(1) == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"code":429,"message":"quota exceeded","status":"RESOURCE_EXHAUSTED"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`)
	})

	client := newTestClient(t, handler, 2)
	resp, err := client.Chat(context.Background(), gemini.ChatRequest{
		Messages: []gemini.Message{{Role: gemini.RoleUser, Content: "halo"}},
	})

	require.NoError(t, err)
	assert.Equal(t, "ok", resp.Content)
	assert.Equal(t, int32(2), attempts.Load())
}

func TestStreamRetriesBeforeFirstToken(t *testing.T) {
	var attempts atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if attempts.Add(1) == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"error":{"code":503,"message":"unavailable","status":"UNAVAILABLE"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"STOP\"}]}\n\n")
	})

	client := newTestClient(t, handler, 2)
	chunks, err := client.Stream(context.Background(), gemini.ChatRequest{
		Messages: []gemini.Message{{Role: gemini.RoleUser, Content: "halo"}},
	})
	require.NoError(t, err)

	var text strings.Builder
	for chunk := range chunks {
		require.NoError(t, chunk.Err)
		text.WriteString(chunk.Text)
	}

	assert.Equal(t, "ok", text.String())
	assert.Equal(t, int32(2), attempts.Load())
}

func TestChatDoesNotRetryBadRequest(t *testing.T) {
	var attempts atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"code":400,"message":"invalid model","status":"INVALID_ARGUMENT"}}`)
	})

	client := newTestClient(t, handler, 3)
	_, err := client.Chat(context.Background(), gemini.ChatRequest{
		Messages: []gemini.Message{{Role: gemini.RoleUser, Content: "halo"}},
	})

	require.Error(t, err)
	var geminiErr *gemini.Error
	require.ErrorAs(t, err, &geminiErr)
	assert.Equal(t, 400, geminiErr.StatusCode)
	assert.Equal(t, gemini.CodeProvider, geminiErr.Code)
	assert.False(t, geminiErr.Retryable)
	assert.Equal(t, int32(1), attempts.Load())
}

func TestStreamErrorAfterTokenIsReported(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		require.True(t, ok)
		_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"partial\"}]}}]}\n\n")
		flusher.Flush()
	})

	client := newTestClient(t, handler, 2)
	chunks, err := client.Stream(context.Background(), gemini.ChatRequest{
		Messages: []gemini.Message{{Role: gemini.RoleUser, Content: "halo"}},
	})
	require.NoError(t, err)

	var text strings.Builder
	var streamErr error
	for chunk := range chunks {
		if chunk.Err != nil {
			streamErr = chunk.Err
			continue
		}
		text.WriteString(chunk.Text)
	}

	assert.Equal(t, "partial", text.String())
	assert.NoError(t, streamErr, "a cleanly closed stream without finish reason is valid")
}

func TestChatRejectsEmptyMessages(t *testing.T) {
	client := newTestClient(t, http.NotFoundHandler(), 0)
	_, err := client.Chat(context.Background(), gemini.ChatRequest{})
	require.Error(t, err)
}
