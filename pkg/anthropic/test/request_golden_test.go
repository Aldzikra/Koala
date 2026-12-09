package anthropic_test

import (
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/anthropic"
	"github.com/aldzikra/koala/pkg/llm"
)

var updateRequestGolden = flag.Bool("update-request", false, "update provider request golden files")

// TestChatRequestGolden pins the JSON body Anthropic receives for one request
// with a system instruction, a tool call, and a tool result.
func TestChatRequestGolden(t *testing.T) {
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var err error
		body, err = io.ReadAll(r.Body)
		require.NoError(t, err)
		answer(w, "end_turn")
	}))
	t.Cleanup(server.Close)

	client, err := anthropic.New(anthropic.Config{
		APIKey:     "test-key",
		Model:      "test-model",
		BaseURL:    server.URL,
		MaxRetries: 0,
	})
	require.NoError(t, err)

	temperature := float32(0.2)
	_, err = client.Chat(t.Context(), llm.ChatRequest{
		SystemInstruction: "You are Koala.",
		Messages: []llm.Message{
			{Role: llm.RoleUser, Content: "Read README.md"},
			{Role: llm.RoleAssistant, Content: "Checking.", FunctionCalls: []llm.ToolCall{{
				ID:   "call_1",
				Name: "read_file",
				Args: map[string]any{"path": "README.md"},
			}}},
			{Role: llm.RoleUser, FunctionResponses: []llm.ToolResult{{
				ID:       "call_1",
				Name:     "read_file",
				Response: map[string]any{"content": "# Koala\n"},
			}}},
		},
		Tools:           []llm.ToolDeclaration{requestTool()},
		Temperature:     &temperature,
		MaxOutputTokens: 256,
	})
	require.NoError(t, err)

	path := filepath.Join("testdata", "chat_request.golden")
	if *updateRequestGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, body, 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(want), string(body), "Anthropic request body changed")
}

func requestTool() llm.ToolDeclaration {
	return llm.ToolDeclaration{
		Name:        "read_file",
		Description: "Read a file from the repository.",
		Parameters: &llm.Schema{
			Type: llm.SchemaObject,
			Properties: map[string]*llm.Schema{
				"path": {Type: llm.SchemaString, Description: "Relative path"},
				"lines": {
					Type:        llm.SchemaArray,
					Description: "Line numbers",
					Items:       &llm.Schema{Type: llm.SchemaInteger},
				},
				"format": {
					Type: llm.SchemaString,
					Enum: []string{"text", "json"},
				},
			},
			Required: []string{"path"},
		},
	}
}
