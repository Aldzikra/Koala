package assistant_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/tool"
	"github.com/aldzikra/koala/pkg/gemini"
)

type writeTool struct{ runs int }

func (w *writeTool) Name() string               { return "danger" }
func (w *writeTool) Description() string        { return "changes state" }
func (w *writeTool) Schema() *gemini.Schema     { return nil }
func (w *writeTool) RequiresConfirmation() bool { return true }
func (w *writeTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	w.runs++
	return tool.Result{Content: "ran"}, nil
}

func TestStreamToolLoop(t *testing.T) {
	approve := func(answer bool) func(context.Context, string, json.RawMessage) bool {
		return func(context.Context, string, json.RawMessage) bool { return answer }
	}
	for name, tc := range map[string]struct {
		confirm func(context.Context, string, json.RawMessage) bool
		runs    int
	}{
		"approved":            {approve(true), 1},
		"rejected":            {approve(false), 0},
		"no prompt is denied": {nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			provider := &mockProvider{}
			provider.streamFn = func(_ context.Context, req gemini.ChatRequest) (<-chan gemini.StreamChunk, error) {
				ch := make(chan gemini.StreamChunk, 1)
				defer close(ch)
				if provider.streamCalls == 1 {
					ch <- gemini.StreamChunk{FunctionCalls: []gemini.FunctionCall{{ID: "c1", Name: "danger", ThoughtSignature: []byte("sig")}}}
				} else {
					ch <- gemini.StreamChunk{Text: "done"}
				}
				return ch, nil
			}
			w := &writeTool{}
			svc := assistant.NewService(provider, newFakeSessions(), nil, nil, assistant.Options{
				Tools:              tool.NewService(".", w),
				ConfirmationPrompt: tc.confirm,
			}, nil)

			events, err := svc.Stream(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "go"})
			require.NoError(t, err)
			var types []assistant.EventType
			for e := range events {
				types = append(types, e.Type)
			}

			assert.Equal(t, tc.runs, w.runs)
			assert.Equal(t, []assistant.EventType{
				assistant.EventToolCall, assistant.EventToolResult, assistant.EventToken, assistant.EventDone,
			}, types)
			require.Len(t, provider.lastStream.Tools, 1)
			require.Len(t, provider.lastStream.Messages, 3)
			assert.Equal(t, []byte("sig"), provider.lastStream.Messages[1].FunctionCalls[0].ThoughtSignature)
			assert.Equal(t, "c1", provider.lastStream.Messages[2].FunctionResponses[0].ID)
		})
	}
}
