package assistant_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/pkg/gemini"
)

type mockProvider struct {
	chatFn   func(context.Context, gemini.ChatRequest) (gemini.ChatResponse, error)
	streamFn func(context.Context, gemini.ChatRequest) (<-chan gemini.StreamChunk, error)

	chatCalls   int
	streamCalls int
	lastChat    gemini.ChatRequest
	lastStream  gemini.ChatRequest
}

func (m *mockProvider) Chat(ctx context.Context, req gemini.ChatRequest) (gemini.ChatResponse, error) {
	m.chatCalls++
	m.lastChat = req
	if m.chatFn == nil {
		return gemini.ChatResponse{}, nil
	}
	return m.chatFn(ctx, req)
}

func (m *mockProvider) Stream(ctx context.Context, req gemini.ChatRequest) (<-chan gemini.StreamChunk, error) {
	m.streamCalls++
	m.lastStream = req
	if m.streamFn == nil {
		ch := make(chan gemini.StreamChunk)
		close(ch)
		return ch, nil
	}
	return m.streamFn(ctx, req)
}

func newService(provider assistant.LLMProvider) (*assistant.Service, *assistant.MemoryHistory) {
	history := assistant.NewMemoryHistory()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	return assistant.NewService(provider, history, assistant.Options{Model: "test-model"}, logger), history
}

func streamChunks(chunks ...gemini.StreamChunk) <-chan gemini.StreamChunk {
	ch := make(chan gemini.StreamChunk, len(chunks))
	for _, chunk := range chunks {
		ch <- chunk
	}
	close(ch)
	return ch
}

func collect(t *testing.T, events <-chan assistant.Event) []assistant.Event {
	t.Helper()
	var out []assistant.Event
	for event := range events {
		out = append(out, event)
	}
	return out
}

func TestChatSuccessAndHistory(t *testing.T) {
	provider := &mockProvider{
		chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{
				Content: "Halo juga!",
				Usage:   gemini.Usage{InputTokens: 5, OutputTokens: 3, TotalTokens: 8},
			}, nil
		},
	}
	svc, history := newService(provider)
	repoRoot := t.TempDir()

	out, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: repoRoot, Message: "halo"})

	require.NoError(t, err)
	assert.Equal(t, "Halo juga!", out.Content)
	assert.True(t, strings.HasPrefix(out.MessageID, "msg_"))
	assert.Equal(t, assistant.Usage{InputTokens: 5, OutputTokens: 3, TotalTokens: 8}, out.Usage)
	assert.Equal(t, 1, provider.chatCalls)

	messages, err := history.History(context.Background(), repoRoot)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	assert.Equal(t, assistant.RoleUser, messages[0].Role)
	assert.Equal(t, "halo", messages[0].Content)
	assert.Equal(t, assistant.RoleAssistant, messages[1].Role)
	assert.Equal(t, out.Content, messages[1].Content)

	// The next turn must include the stored conversation plus the new message.
	_, err = svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: repoRoot, Message: "lagi"})
	require.NoError(t, err)
	require.Len(t, provider.lastChat.Messages, 3)
	assert.Equal(t, gemini.RoleUser, provider.lastChat.Messages[0].Role)
	assert.Equal(t, gemini.RoleModel, provider.lastChat.Messages[1].Role)
	assert.Equal(t, "lagi", provider.lastChat.Messages[2].Content)
}

func TestChatValidation(t *testing.T) {
	provider := &mockProvider{}
	svc, _ := newService(provider)

	_, err := svc.Chat(context.Background(), assistant.ChatInput{Message: "   "})

	require.Error(t, err)
	var svcErr *assistant.Error
	require.ErrorAs(t, err, &svcErr)
	assert.Equal(t, assistant.KindValidation, svcErr.Kind)
	assert.Equal(t, 0, provider.chatCalls)
}

func TestChatProviderError(t *testing.T) {
	providerErr := &gemini.Error{
		StatusCode: 429,
		Code:       gemini.CodeRateLimited,
		Message:    "quota exceeded",
	}
	provider := &mockProvider{
		chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{}, providerErr
		},
	}
	svc, history := newService(provider)

	_, err := svc.Chat(context.Background(), assistant.ChatInput{Message: "halo"})

	require.Error(t, err)
	var svcErr *assistant.Error
	require.ErrorAs(t, err, &svcErr)
	assert.Equal(t, assistant.KindRateLimited, svcErr.Kind)
	assert.Contains(t, svcErr.Error(), "quota exceeded")
	assert.ErrorIs(t, err, providerErr)

	messages, err := history.History(context.Background(), ".")
	require.NoError(t, err)
	assert.Empty(t, messages, "failed turns must not be persisted")
}

func TestChatEmptyProviderResponse(t *testing.T) {
	provider := &mockProvider{
		chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{}, nil
		},
	}
	svc, _ := newService(provider)

	_, err := svc.Chat(context.Background(), assistant.ChatInput{Message: "halo"})

	require.Error(t, err)
	var svcErr *assistant.Error
	require.ErrorAs(t, err, &svcErr)
	assert.Equal(t, assistant.KindProvider, svcErr.Kind)
}

func TestStreamTokensAndDone(t *testing.T) {
	provider := &mockProvider{
		streamFn: func(_ context.Context, _ gemini.ChatRequest) (<-chan gemini.StreamChunk, error) {
			usage := gemini.Usage{InputTokens: 2, OutputTokens: 2, TotalTokens: 4}
			return streamChunks(
				gemini.StreamChunk{Text: "Ha"},
				gemini.StreamChunk{Text: "lo"},
				gemini.StreamChunk{Usage: &usage, FinishReason: "STOP"},
			), nil
		},
	}
	svc, history := newService(provider)
	repoRoot := t.TempDir()

	events, err := svc.Stream(context.Background(), assistant.ChatInput{RepoRoot: repoRoot, Message: "halo"})
	require.NoError(t, err)

	got := collect(t, events)
	require.Len(t, got, 3)
	assert.Equal(t, assistant.EventToken, got[0].Type)
	assert.Equal(t, "Ha", got[0].Text)
	assert.Equal(t, assistant.EventToken, got[1].Type)
	assert.Equal(t, "lo", got[1].Text)
	assert.Equal(t, assistant.EventDone, got[2].Type)
	assert.True(t, strings.HasPrefix(got[2].MessageID, "msg_"))
	require.NotNil(t, got[2].Usage)
	assert.Equal(t, 2, got[2].Usage.OutputTokens)

	messages, err := history.History(context.Background(), repoRoot)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	assert.Equal(t, "halo", messages[0].Content)
	assert.Equal(t, "Halo", messages[1].Content)
}

func TestStreamValidation(t *testing.T) {
	svc, _ := newService(&mockProvider{})

	events, err := svc.Stream(context.Background(), assistant.ChatInput{})

	require.Error(t, err)
	assert.Nil(t, events)
	var svcErr *assistant.Error
	require.ErrorAs(t, err, &svcErr)
	assert.Equal(t, assistant.KindValidation, svcErr.Kind)
}

func TestStreamProviderStartError(t *testing.T) {
	provider := &mockProvider{
		streamFn: func(_ context.Context, _ gemini.ChatRequest) (<-chan gemini.StreamChunk, error) {
			return nil, &gemini.Error{Code: gemini.CodeProvider, Message: "boom"}
		},
	}
	svc, _ := newService(provider)

	events, err := svc.Stream(context.Background(), assistant.ChatInput{Message: "halo"})
	require.NoError(t, err)

	got := collect(t, events)
	require.Len(t, got, 1)
	assert.Equal(t, assistant.EventError, got[0].Type)
	require.NotNil(t, got[0].Err)
	assert.Equal(t, assistant.KindProvider, got[0].Err.Kind)
}

func TestStreamErrorAfterTokenDoesNotPersist(t *testing.T) {
	provider := &mockProvider{
		streamFn: func(_ context.Context, _ gemini.ChatRequest) (<-chan gemini.StreamChunk, error) {
			return streamChunks(
				gemini.StreamChunk{Text: "partial"},
				gemini.StreamChunk{Err: &gemini.Error{Code: gemini.CodeTimeout, Message: "too slow"}},
			), nil
		},
	}
	svc, history := newService(provider)
	repoRoot := t.TempDir()

	events, err := svc.Stream(context.Background(), assistant.ChatInput{RepoRoot: repoRoot, Message: "halo"})
	require.NoError(t, err)

	got := collect(t, events)
	require.Len(t, got, 2)
	assert.Equal(t, assistant.EventToken, got[0].Type)
	assert.Equal(t, assistant.EventError, got[1].Type)
	require.NotNil(t, got[1].Err)
	assert.Equal(t, assistant.KindTimeout, got[1].Err.Kind)

	messages, err := history.History(context.Background(), repoRoot)
	require.NoError(t, err)
	assert.Empty(t, messages)
}

func TestHistoryScopedByRepoRoot(t *testing.T) {
	provider := &mockProvider{
		chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{Content: "ok"}, nil
		},
	}
	svc, history := newService(provider)
	first := t.TempDir()
	second := t.TempDir()

	_, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: first, Message: "one"})
	require.NoError(t, err)
	_, err = svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: second, Message: "two"})
	require.NoError(t, err)

	firstHistory, err := history.History(context.Background(), first)
	require.NoError(t, err)
	secondHistory, err := history.History(context.Background(), second)
	require.NoError(t, err)
	require.Len(t, firstHistory, 2)
	require.Len(t, secondHistory, 2)
	assert.Equal(t, "one", firstHistory[0].Content)
	assert.Equal(t, "two", secondHistory[0].Content)
}

func TestChatProviderTimeoutMapping(t *testing.T) {
	provider := &mockProvider{
		chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{}, context.DeadlineExceeded
		},
	}
	svc, _ := newService(provider)

	_, err := svc.Chat(context.Background(), assistant.ChatInput{Message: "halo"})

	require.Error(t, err)
	var svcErr *assistant.Error
	require.ErrorAs(t, err, &svcErr)
	assert.Equal(t, assistant.KindTimeout, svcErr.Kind)
}

func TestServiceDefaults(t *testing.T) {
	provider := &mockProvider{
		chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{Content: "ok"}, nil
		},
	}
	svc := assistant.NewService(provider, nil, assistant.Options{}, nil)

	out, err := svc.Chat(context.Background(), assistant.ChatInput{Message: "halo"})

	require.NoError(t, err)
	assert.Equal(t, "ok", out.Content)
}

func TestMemoryHistoryContextCancellation(t *testing.T) {
	history := assistant.NewMemoryHistory()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := history.History(ctx, ".")
	require.Error(t, err)

	err = history.Append(ctx, ".", assistant.Message{Content: "x"})
	require.Error(t, err)
}
