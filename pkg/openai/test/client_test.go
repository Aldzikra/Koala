package openai_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/openai"
)

func client(t *testing.T, handler http.HandlerFunc) *openai.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c, err := openai.New(openai.Config{APIKey: "k", Model: "m", BaseURL: server.URL + "/v1/", MaxRetries: 1, RetryBaseDelay: time.Millisecond})
	require.NoError(t, err)
	return c
}

func sse(w io.Writer, events ...string) {
	for _, event := range events {
		_, _ = io.WriteString(w, "data: "+event+"\n\n")
	}
}

var hello = gemini.ChatRequest{
	SystemInstruction: "sys",
	Messages:          []gemini.Message{{Role: gemini.RoleUser, Content: "hi"}},
	Tools: []gemini.ToolDeclaration{{Name: "git_add", Parameters: &gemini.Schema{
		Type: gemini.SchemaObject, Required: []string{"paths"},
		Properties: map[string]*gemini.Schema{"paths": {Type: gemini.SchemaArray, Items: &gemini.Schema{Type: gemini.SchemaString}}},
	}}, {Name: "git_status"}},
}

func TestToolRoundTrip(t *testing.T) {
	var bodies []map[string]any
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/chat/completions", r.URL.Path)
		assert.Equal(t, "Bearer k", r.Header.Get("Authorization"))
		var body map[string]any
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		bodies = append(bodies, body)
		sse(w, `{"choices":[{"delta":{"reasoning_content":"think","content":"ok "}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"git_add","arguments":"{\"paths\":"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"[\".\"]}"}},{"index":1,"id":"b","function":{"name":"git_status","arguments":""}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":7,"completion_tokens":3,"total_tokens":10}}`, "[DONE]")
	})
	resp, err := c.Chat(context.Background(), hello)
	require.NoError(t, err)
	assert.Equal(t, "ok ", resp.Content)
	assert.Equal(t, 10, resp.Usage.TotalTokens)
	require.Len(t, resp.FunctionCalls, 2)
	assert.Equal(t, map[string]any{"paths": []any{"."}}, resp.FunctionCalls[0].Args)

	tools, _ := json.Marshal(bodies[0]["tools"])
	assert.JSONEq(t, `[{"type":"function","function":{"name":"git_add","description":"","parameters":{"type":"object","required":["paths"],"properties":{"paths":{"type":"array","items":{"type":"string"}}}}}},
		{"type":"function","function":{"name":"git_status","description":"","parameters":{"type":"object","properties":{}}}}]`, string(tools))
	assert.NotContains(t, bodies[0], "temperature")

	next := hello
	next.Messages = append(next.Messages,
		gemini.Message{Role: gemini.RoleModel, Content: resp.Content, FunctionCalls: resp.FunctionCalls},
		gemini.Message{Role: gemini.RoleUser, FunctionResponses: []gemini.FunctionResponse{
			{ID: "a", Response: map[string]any{"content": "x"}}, {ID: "b", Response: map[string]any{"error": "y"}}}})
	_, err = c.Chat(context.Background(), next)
	require.NoError(t, err)
	messages, _ := json.Marshal(bodies[1]["messages"])
	assert.JSONEq(t, `[{"role":"system","content":"sys"},{"role":"user","content":"hi"},
		{"role":"assistant","content":"ok ","reasoning_content":"think","tool_calls":[
			{"id":"a","type":"function","function":{"name":"git_add","arguments":"{\"paths\":[\".\"]}"}},
			{"id":"b","type":"function","function":{"name":"git_status","arguments":"{}"}}]},
		{"role":"tool","tool_call_id":"a","content":"{\"content\":\"x\"}"},
		{"role":"tool","tool_call_id":"b","content":"{\"error\":\"y\"}"}]`, string(messages))
}

func TestFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		want   string
		calls  int
	}{
		"bad key":             {401, `{"error":{"message":"Incorrect API key provided"}}`, "Incorrect API key", 1},
		"overload is retried": {503, `{"error":"busy"}`, "busy", 2},
		"cut connection":      {200, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"x","arguments":"{}"}}]}}]}` + "\n\n", "ended early", 2},
		"cut tool call":       {200, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"x","arguments":"{"}}]},"finish_reason":"length"}]}` + "\n\n", "output limit", 1},
		"invalid arguments":   {200, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"x","arguments":"{"}}]},"finish_reason":"tool_calls"}]}` + "\n\n", "invalid tool arguments", 1},
		"error in stream":     {200, `data: {"error":{"message":"boom"}}` + "\n\n", "boom", 2},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			c := client(t, func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			resp, err := c.Chat(context.Background(), hello)
			require.ErrorContains(t, err, tc.want)
			assert.Empty(t, resp.FunctionCalls, "a broken answer must never run a tool")
			assert.Equal(t, tc.calls, calls)
		})
	}
}

func TestModels(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/models", r.URL.Path)
		_, _ = io.WriteString(w, `{"data":[{"id":"m1"},{"id":"m2"}]}`)
	})
	models, err := c.Models(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"m1", "m2"}, models)
}
