package openai_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/llm"
)

func collectStream(t *testing.T, chunks <-chan llm.StreamChunk) []llm.StreamChunk {
	t.Helper()
	var out []llm.StreamChunk
	for chunk := range chunks {
		out = append(out, chunk)
	}
	return out
}

func TestStreamRecordedTextWithUsage(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w,
			`{"choices":[{"delta":{"content":"Hel"}}]}`,
			`{"choices":[{"delta":{"content":"lo"}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"stop"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":4,"completion_tokens":2,"total_tokens":6}}`,
			"[DONE]")
	})

	chunks, err := c.Stream(context.Background(), hello)
	require.NoError(t, err)
	events := collectStream(t, chunks)

	var text strings.Builder
	for _, event := range events {
		require.NoError(t, event.Err)
		text.WriteString(event.Text)
	}
	assert.Equal(t, "Hello", text.String())

	last := events[len(events)-1]
	require.NotNil(t, last.Usage)
	assert.Equal(t, 4, last.Usage.InputTokens)
	assert.Equal(t, 2, last.Usage.OutputTokens)
	assert.Equal(t, 6, last.Usage.TotalTokens)
	assert.Equal(t, "stop", last.FinishReason)
}

func TestStreamRecordedSplitToolCall(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_a","function":{"name":"git_add","arguments":"{\"paths\":"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"[\".\"]}"}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":9,"completion_tokens":5,"total_tokens":14}}`,
			"[DONE]")
	})

	chunks, err := c.Stream(context.Background(), hello)
	require.NoError(t, err)
	events := collectStream(t, chunks)

	last := events[len(events)-1]
	require.NoError(t, last.Err)
	require.Len(t, last.FunctionCalls, 1)
	assert.Equal(t, "call_a", last.FunctionCalls[0].ID)
	assert.Equal(t, "git_add", last.FunctionCalls[0].Name)
	assert.Equal(t, map[string]any{"paths": []any{"."}}, last.FunctionCalls[0].Args)
	require.NotNil(t, last.Usage)
	assert.Equal(t, 14, last.Usage.TotalTokens)
}

func TestStreamRecordedMidStreamError(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w,
			`{"choices":[{"delta":{"content":"partial "}}]}`,
			`{"error":{"message":"provider exploded"}}`)
	})

	chunks, err := c.Stream(context.Background(), hello)
	require.NoError(t, err)
	events := collectStream(t, chunks)

	var text strings.Builder
	var streamErr error
	for _, event := range events {
		if event.Err != nil {
			streamErr = event.Err
			continue
		}
		assert.Empty(t, event.FunctionCalls, "a broken stream must not deliver tool calls")
		text.WriteString(event.Text)
	}
	assert.Equal(t, "partial ", text.String())
	require.Error(t, streamErr)
	assert.Contains(t, streamErr.Error(), "provider exploded")
}
