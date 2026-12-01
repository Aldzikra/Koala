package anthropic_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/anthropic"
	"github.com/aldzikra/koala/pkg/gemini"
)

func event(w io.Writer, kind, data string) {
	_, _ = io.WriteString(w, "event: "+kind+"\ndata: "+data+"\n\n")
}

func answer(w http.ResponseWriter, stop string) {
	w.Header().Set("Content-Type", "text/event-stream")
	event(w, "message_start", `{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":5,"output_tokens":0}}}`)
	event(w, "content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`)
	event(w, "content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"c2ln"}}`)
	event(w, "content_block_stop", `{"type":"content_block_stop","index":0}`)
	event(w, "content_block_start", `{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`)
	event(w, "content_block_delta", `{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"hello"}}`)
	event(w, "content_block_stop", `{"type":"content_block_stop","index":1}`)
	event(w, "content_block_start", `{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"t1","name":"git_add","input":{}}}`)
	event(w, "content_block_delta", `{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"paths\":[\".\"]}"}}`)
	event(w, "content_block_stop", `{"type":"content_block_stop","index":2}`)
	event(w, "message_delta", `{"type":"message_delta","delta":{"stop_reason":"`+stop+`"},"usage":{"output_tokens":4}}`)
	event(w, "message_stop", `{"type":"message_stop"}`)
}

func newClient(t *testing.T, handler http.HandlerFunc) *anthropic.Client {
	t.Helper()
	// Ambient settings must not redirect or decorate Koala's requests.
	t.Setenv("ANTHROPIC_BASE_URL", "http://127.0.0.1:1")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "other-secret")
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c, err := anthropic.New(anthropic.Config{APIKey: "k", Model: "claude-x", BaseURL: server.URL})
	require.NoError(t, err)
	return c
}

func TestToolRoundTrip(t *testing.T) {
	var bodies []string
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer k", r.Header.Get("Authorization"))
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(body))
		answer(w, "tool_use")
	})
	req := gemini.ChatRequest{
		SystemInstruction: "sys",
		Messages:          []gemini.Message{{Role: gemini.RoleUser, Content: "hi"}},
		Tools: []gemini.ToolDeclaration{{Name: "git_add", Description: "d", Parameters: &gemini.Schema{
			Type: gemini.SchemaObject, Required: []string{"paths"},
			Properties: map[string]*gemini.Schema{"paths": {Type: gemini.SchemaArray, Items: &gemini.Schema{Type: gemini.SchemaString}}},
		}}, {Name: "git_status"}},
	}
	resp, err := c.Chat(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, "hello", resp.Content)
	assert.Equal(t, 9, resp.Usage.TotalTokens)
	require.Len(t, resp.FunctionCalls, 1)
	assert.Equal(t, map[string]any{"paths": []any{"."}}, resp.FunctionCalls[0].Args)
	assert.NotContains(t, bodies[0], "temperature")
	assert.NotContains(t, bodies[0], `"thinking"`)

	req.Messages = append(req.Messages,
		gemini.Message{Role: gemini.RoleModel, Content: resp.Content, FunctionCalls: resp.FunctionCalls},
		gemini.Message{Role: gemini.RoleUser, FunctionResponses: []gemini.FunctionResponse{{ID: "t1", Response: map[string]any{"error": "no"}}}})
	_, err = c.Chat(context.Background(), req)
	require.NoError(t, err)

	var second struct {
		Messages []json.RawMessage `json:"messages"`
		Tools    []struct {
			InputSchema json.RawMessage `json:"input_schema"`
		} `json:"tools"`
	}
	require.NoError(t, json.Unmarshal([]byte(bodies[1]), &second))
	require.Len(t, second.Messages, 3)
	assert.JSONEq(t, `{"role":"assistant","content":[{"type":"thinking","thinking":"","signature":"c2ln"},{"type":"text","text":"hello"},{"type":"tool_use","id":"t1","name":"git_add","input":{"paths":["."]}}]}`, string(second.Messages[1]))
	assert.Contains(t, string(second.Messages[2]), `"is_error":true`)
	assert.JSONEq(t, `{"type":"object","properties":{"paths":{"type":"array","items":{"type":"string"}}},"required":["paths"]}`, string(second.Tools[0].InputSchema))
	assert.JSONEq(t, `{"type":"object","properties":{}}`, string(second.Tools[1].InputSchema))
}

func TestBrokenAnswersRunNoTools(t *testing.T) {
	for _, stop := range []string{"max_tokens", "refusal"} {
		c := newClient(t, func(w http.ResponseWriter, _ *http.Request) { answer(w, stop) })
		chunks, err := c.Stream(context.Background(), gemini.ChatRequest{Messages: []gemini.Message{{Role: gemini.RoleUser, Content: "hi"}}})
		require.NoError(t, err)
		failed := false
		for chunk := range chunks {
			assert.Empty(t, chunk.FunctionCalls)
			failed = failed || chunk.Err != nil
		}
		assert.True(t, failed, stop)
	}
}

func TestErrorsAndModels(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = io.WriteString(w, `{"data":[{"id":"claude-a","type":"model"}],"has_more":false}`)
			return
		}
		w.WriteHeader(401)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
	})
	models, err := c.Models(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"claude-a"}, models)
	_, err = c.Chat(context.Background(), gemini.ChatRequest{Messages: []gemini.Message{{Role: gemini.RoleUser, Content: "hi"}}})
	var failure *gemini.Error
	require.ErrorAs(t, err, &failure)
	assert.Equal(t, 401, failure.StatusCode)
	assert.Equal(t, "invalid x-api-key", failure.Message)
}
