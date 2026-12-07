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
	"github.com/aldzikra/koala/pkg/gemini"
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
	_, err = client.Chat(t.Context(), gemini.ChatRequest{
		SystemInstruction: "You are Koala.",
		Messages: []gemini.Message{
			{Role: gemini.RoleUser, Content: "Read README.md"},
			{Role: gemini.RoleModel, Content: "Checking.", FunctionCalls: []gemini.FunctionCall{{
				ID:   "call_1",
				Name: "read_file",
				Args: map[string]any{"path": "README.md"},
			}}},
			{Role: gemini.RoleUser, FunctionResponses: []gemini.FunctionResponse{{
				ID:       "call_1",
				Name:     "read_file",
				Response: map[string]any{"content": "# Koala\n"},
			}}},
		},
		Tools:           []gemini.ToolDeclaration{requestTool()},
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

func requestTool() gemini.ToolDeclaration {
	return gemini.ToolDeclaration{
		Name:        "read_file",
		Description: "Read a file from the repository.",
		Parameters: &gemini.Schema{
			Type: gemini.SchemaObject,
			Properties: map[string]*gemini.Schema{
				"path": {Type: gemini.SchemaString, Description: "Relative path"},
				"lines": {
					Type:        gemini.SchemaArray,
					Description: "Line numbers",
					Items:       &gemini.Schema{Type: gemini.SchemaInteger},
				},
				"format": {
					Type: gemini.SchemaString,
					Enum: []string{"text", "json"},
				},
			},
			Required: []string{"path"},
		},
	}
}
