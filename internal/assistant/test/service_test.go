package assistant_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/prompt"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/internal/session"
	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/utils"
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

// fakeSessions implements assistant.SessionStore in memory, including the
// one-active-session-per-repository rule.
type fakeSessions struct {
	mu sync.Mutex

	currentErr error
	historyErr error
	appendErr  error

	sessions map[string]session.Session
	messages map[string][]session.Message

	appendCalls int
}

func newFakeSessions() *fakeSessions {
	return &fakeSessions{
		sessions: make(map[string]session.Session),
		messages: make(map[string][]session.Message),
	}
}

func (f *fakeSessions) Current(ctx context.Context, repoRoot string) (session.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return session.Session{}, err
	}
	if f.currentErr != nil {
		return session.Session{}, f.currentErr
	}
	if sess, ok := f.sessions[repoRoot]; ok {
		return sess, nil
	}
	sess := session.Session{
		ID:        utils.NewID("ses"),
		RepoRoot:  repoRoot,
		Status:    session.StatusActive,
		StartedAt: time.Now().UTC(),
	}
	f.sessions[repoRoot] = sess
	return sess, nil
}

func (f *fakeSessions) History(ctx context.Context, sessionID string) ([]session.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f.historyErr != nil {
		return nil, f.historyErr
	}
	return append([]session.Message(nil), f.messages[sessionID]...), nil
}

func (f *fakeSessions) Append(ctx context.Context, sessionID string, messages ...session.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.appendCalls++
	if f.appendErr != nil {
		return f.appendErr
	}
	for i := range messages {
		if messages[i].SessionID == "" {
			messages[i].SessionID = sessionID
		}
	}
	f.messages[sessionID] = append(f.messages[sessionID], messages...)
	return nil
}

func (f *fakeSessions) historyFor(sessionID string) []session.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]session.Message(nil), f.messages[sessionID]...)
}

func (f *fakeSessions) sessionFor(repoRoot string) (session.Session, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sess, ok := f.sessions[repoRoot]
	return sess, ok
}

// fakePrompts records the data passed to the renderer.
type fakePrompts struct {
	err         error
	instruction string
	rendered    []prompt.Data
}

func (f *fakePrompts) Render(_ context.Context, data prompt.Data) (string, error) {
	f.rendered = append(f.rendered, data)
	if f.err != nil {
		return "", f.err
	}
	if f.instruction != "" {
		return f.instruction, nil
	}
	return "system prompt for " + data.RepoName, nil
}

func (f *fakePrompts) last() prompt.Data {
	if len(f.rendered) == 0 {
		return prompt.Data{}
	}
	return f.rendered[len(f.rendered)-1]
}

// fakeRepo supplies repository context without touching the filesystem.
type fakeRepo struct {
	tree    repository.Tree
	treeErr error
	files   map[string]repository.FileContent
	readErr map[string]error
	reads   []string
}

func (f *fakeRepo) Tree(_ context.Context, _ string) (repository.Tree, error) {
	if f.treeErr != nil {
		return repository.Tree{}, f.treeErr
	}
	return f.tree, nil
}

func (f *fakeRepo) ReadFile(_ context.Context, _, path string) (repository.FileContent, error) {
	f.reads = append(f.reads, path)
	if err, ok := f.readErr[path]; ok {
		return repository.FileContent{}, err
	}
	if content, ok := f.files[path]; ok {
		return content, nil
	}
	return repository.FileContent{}, fmt.Errorf("file %q not found", path)
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func newService(
	provider assistant.LLMProvider,
	sessions assistant.SessionStore,
	prompts assistant.PromptRenderer,
	repo assistant.RepoContext,
) *assistant.Service {
	return assistant.NewService(provider, sessions, prompts, repo, assistant.Options{
		Model: "test-model",
		Now: func() time.Time {
			return time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
		},
	}, testLogger())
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

func TestChatSuccessPersistsAndReplaysHistory(t *testing.T) {
	provider := &mockProvider{
		chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{
				Content: "Halo juga!",
				Usage:   gemini.Usage{InputTokens: 5, OutputTokens: 3, TotalTokens: 8},
			}, nil
		},
	}
	sessions := newFakeSessions()
	prompts := &fakePrompts{}
	repo := &fakeRepo{
		tree: repository.Tree{Entries: []repository.TreeEntry{
			{Path: "cmd", IsDir: true},
			{Path: "main.go"},
		}},
	}
	svc := newService(provider, sessions, prompts, repo)
	repoRoot := t.TempDir()

	out, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: repoRoot, Message: "halo"})

	require.NoError(t, err)
	assert.Equal(t, "Halo juga!", out.Content)
	assert.True(t, strings.HasPrefix(out.MessageID, "msg_"))
	assert.Equal(t, assistant.Usage{InputTokens: 5, OutputTokens: 3, TotalTokens: 8}, out.Usage)
	assert.Equal(t, 1, provider.chatCalls)
	assert.Equal(t, "test-model", provider.lastChat.Model)
	assert.Equal(t, "system prompt for "+filepath.Base(repoRoot), provider.lastChat.SystemInstruction)

	// Prompt data comes from the repository context and injected clock.
	data := prompts.last()
	assert.Equal(t, filepath.Base(repoRoot), data.RepoName)
	assert.Equal(t, repoRoot, data.RepoRoot)
	assert.Equal(t, "2026-11-30", data.Date)
	assert.Contains(t, data.Tree, "main.go")

	sess, ok := sessions.sessionFor(repoRoot)
	require.True(t, ok)
	history := sessions.historyFor(sess.ID)
	require.Len(t, history, 2)
	assert.Equal(t, session.RoleUser, history[0].Role)
	assert.Equal(t, "halo", history[0].Content)
	assert.Equal(t, session.RoleAssistant, history[1].Role)
	assert.Equal(t, out.Content, history[1].Content)
	assert.Equal(t, out.MessageID, history[1].ID)
	assert.Equal(t, 5, history[1].InputTokens)
	assert.Equal(t, 3, history[1].OutputTokens)

	// The next turn must include the stored conversation plus the new message.
	_, err = svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: repoRoot, Message: "lagi"})
	require.NoError(t, err)
	require.Len(t, provider.lastChat.Messages, 3)
	assert.Equal(t, gemini.RoleUser, provider.lastChat.Messages[0].Role)
	assert.Equal(t, "halo", provider.lastChat.Messages[0].Content)
	assert.Equal(t, gemini.RoleModel, provider.lastChat.Messages[1].Role)
	assert.Equal(t, "lagi", provider.lastChat.Messages[2].Content)
}

func TestChatIncludesContextFiles(t *testing.T) {
	provider := &mockProvider{
		chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{Content: "ok"}, nil
		},
	}
	repo := &fakeRepo{
		files: map[string]repository.FileContent{
			"main.go":       {Path: "main.go", Content: "package main"},
			"internal/a.go": {Path: "internal/a.go", Content: "package internal", Truncated: true},
		},
	}
	prompts := &fakePrompts{}
	svc := newService(provider, newFakeSessions(), prompts, repo)

	_, err := svc.Chat(context.Background(), assistant.ChatInput{
		RepoRoot: t.TempDir(),
		Message:  "explain",
		Files:    []string{"main.go", " main.go ", "", "internal/a.go"},
	})

	require.NoError(t, err)
	assert.Equal(t, []string{"main.go", "internal/a.go"}, repo.reads, "duplicates and blanks are skipped")

	files := prompts.last().Files
	require.Len(t, files, 2)
	assert.Equal(t, "main.go", files[0].Path)
	assert.Equal(t, "package main", files[0].Content)
	assert.False(t, files[0].Truncated)
	assert.Equal(t, "internal/a.go", files[1].Path)
	assert.True(t, files[1].Truncated)
}

func TestChatContextFileErrors(t *testing.T) {
	baseRepo := func() *fakeRepo {
		return &fakeRepo{
			files: map[string]repository.FileContent{
				"a.go": {Path: "a.go", Content: strings.Repeat("x", 64)},
			},
			readErr: map[string]error{
				".env": repository.ErrSecretFile,
			},
		}
	}

	t.Run("secret file", func(t *testing.T) {
		svc := newService(&mockProvider{}, newFakeSessions(), &fakePrompts{}, baseRepo())

		_, err := svc.Chat(context.Background(), assistant.ChatInput{
			RepoRoot: t.TempDir(), Message: "x", Files: []string{".env"},
		})

		var svcErr *assistant.Error
		require.ErrorAs(t, err, &svcErr)
		assert.Equal(t, assistant.KindValidation, svcErr.Kind)
		assert.Contains(t, svcErr.Message, "cannot read context file")
	})

	t.Run("too many files", func(t *testing.T) {
		svc := assistant.NewService(&mockProvider{}, newFakeSessions(), &fakePrompts{}, baseRepo(), assistant.Options{
			MaxContextFiles: 1,
		}, testLogger())

		_, err := svc.Chat(context.Background(), assistant.ChatInput{
			RepoRoot: t.TempDir(), Message: "x", Files: []string{"a.go", "b.go"},
		})

		var svcErr *assistant.Error
		require.ErrorAs(t, err, &svcErr)
		assert.Equal(t, assistant.KindValidation, svcErr.Kind)
	})

	t.Run("too large", func(t *testing.T) {
		svc := assistant.NewService(&mockProvider{}, newFakeSessions(), &fakePrompts{}, baseRepo(), assistant.Options{
			MaxContextBytes: 8,
		}, testLogger())

		_, err := svc.Chat(context.Background(), assistant.ChatInput{
			RepoRoot: t.TempDir(), Message: "x", Files: []string{"a.go"},
		})

		var svcErr *assistant.Error
		require.ErrorAs(t, err, &svcErr)
		assert.Equal(t, assistant.KindValidation, svcErr.Kind)
		assert.Contains(t, svcErr.Message, "too large")
	})

	t.Run("missing repository context", func(t *testing.T) {
		svc := newService(&mockProvider{}, newFakeSessions(), &fakePrompts{}, nil)

		_, err := svc.Chat(context.Background(), assistant.ChatInput{
			RepoRoot: t.TempDir(), Message: "x", Files: []string{"a.go"},
		})

		var svcErr *assistant.Error
		require.ErrorAs(t, err, &svcErr)
		assert.Equal(t, assistant.KindInternal, svcErr.Kind)
	})
}

func TestChatTruncatesLargeTree(t *testing.T) {
	repo := &fakeRepo{tree: repository.Tree{Entries: []repository.TreeEntry{
		{Path: strings.Repeat("a", 50)},
	}}}
	prompts := &fakePrompts{}
	svc := assistant.NewService(
		&mockProvider{chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{Content: "ok"}, nil
		}},
		newFakeSessions(), prompts, repo,
		assistant.Options{MaxTreeBytes: 10},
		testLogger(),
	)

	_, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "x"})
	require.NoError(t, err)

	tree := prompts.last().Tree
	assert.Len(t, strings.TrimSuffix(tree, "... (tree truncated)\n"), 10)
	assert.Contains(t, tree, "(tree truncated)")
}

func TestChatTreeError(t *testing.T) {
	repo := &fakeRepo{treeErr: errors.New("walk failed")}
	svc := newService(&mockProvider{}, newFakeSessions(), &fakePrompts{}, repo)

	_, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "x"})

	var svcErr *assistant.Error
	require.ErrorAs(t, err, &svcErr)
	assert.Equal(t, assistant.KindInternal, svcErr.Kind)
	assert.Contains(t, svcErr.Message, "repository tree")
}

func TestChatValidation(t *testing.T) {
	provider := &mockProvider{}
	svc := newService(provider, newFakeSessions(), &fakePrompts{}, &fakeRepo{})

	_, err := svc.Chat(context.Background(), assistant.ChatInput{Message: "   "})

	var svcErr *assistant.Error
	require.ErrorAs(t, err, &svcErr)
	assert.Equal(t, assistant.KindValidation, svcErr.Kind)
	assert.Equal(t, 0, provider.chatCalls)

	notDir := filepath.Join(t.TempDir(), "file.txt")
	require.NoError(t, os.WriteFile(notDir, []byte("x"), 0o600))
	_, err = svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: notDir, Message: "x"})
	require.ErrorAs(t, err, &svcErr)
	assert.Equal(t, assistant.KindValidation, svcErr.Kind)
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
	sessions := newFakeSessions()
	svc := newService(provider, sessions, &fakePrompts{}, &fakeRepo{})

	_, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "halo"})

	var svcErr *assistant.Error
	require.ErrorAs(t, err, &svcErr)
	assert.Equal(t, assistant.KindRateLimited, svcErr.Kind)
	assert.Contains(t, svcErr.Error(), "quota exceeded")
	assert.ErrorIs(t, err, providerErr)
	assert.Equal(t, 0, sessions.appendCalls, "failed turns must not be persisted")
}

func TestChatEmptyProviderResponse(t *testing.T) {
	provider := &mockProvider{
		chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{Content: "   "}, nil
		},
	}
	svc := newService(provider, newFakeSessions(), &fakePrompts{}, &fakeRepo{})

	_, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "halo"})

	var svcErr *assistant.Error
	require.ErrorAs(t, err, &svcErr)
	assert.Equal(t, assistant.KindProvider, svcErr.Kind)
}

func TestChatProviderTimeoutMapping(t *testing.T) {
	provider := &mockProvider{
		chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{}, context.DeadlineExceeded
		},
	}
	svc := newService(provider, newFakeSessions(), &fakePrompts{}, &fakeRepo{})

	_, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "halo"})

	var svcErr *assistant.Error
	require.ErrorAs(t, err, &svcErr)
	assert.Equal(t, assistant.KindTimeout, svcErr.Kind)
}

func TestChatSessionAndPromptFailures(t *testing.T) {
	t.Run("current", func(t *testing.T) {
		sessions := newFakeSessions()
		sessions.currentErr = errors.New("db down")
		svc := newService(&mockProvider{}, sessions, &fakePrompts{}, &fakeRepo{})

		_, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "x"})

		var svcErr *assistant.Error
		require.ErrorAs(t, err, &svcErr)
		assert.Equal(t, assistant.KindInternal, svcErr.Kind)
	})

	t.Run("history", func(t *testing.T) {
		sessions := newFakeSessions()
		sessions.historyErr = errors.New("db down")
		svc := newService(&mockProvider{}, sessions, &fakePrompts{}, &fakeRepo{})

		_, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "x"})

		var svcErr *assistant.Error
		require.ErrorAs(t, err, &svcErr)
		assert.Equal(t, assistant.KindInternal, svcErr.Kind)
	})

	t.Run("prompt", func(t *testing.T) {
		prompts := &fakePrompts{err: errors.New("template broken")}
		svc := newService(&mockProvider{}, newFakeSessions(), prompts, &fakeRepo{})

		_, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "x"})

		var svcErr *assistant.Error
		require.ErrorAs(t, err, &svcErr)
		assert.Equal(t, assistant.KindInternal, svcErr.Kind)
		assert.Contains(t, svcErr.Message, "system prompt")
	})

	t.Run("append", func(t *testing.T) {
		sessions := newFakeSessions()
		sessions.appendErr = errors.New("disk full")
		provider := &mockProvider{chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{Content: "ok"}, nil
		}}
		svc := newService(provider, sessions, &fakePrompts{}, &fakeRepo{})

		_, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "x"})

		var svcErr *assistant.Error
		require.ErrorAs(t, err, &svcErr)
		assert.Equal(t, assistant.KindInternal, svcErr.Kind)
		assert.Contains(t, svcErr.Message, "save session history")
	})

	t.Run("nil sessions", func(t *testing.T) {
		svc := newService(&mockProvider{}, nil, &fakePrompts{}, &fakeRepo{})

		_, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "x"})

		var svcErr *assistant.Error
		require.ErrorAs(t, err, &svcErr)
		assert.Equal(t, assistant.KindInternal, svcErr.Kind)
	})
}

func TestChatUsesSystemInstructionWithoutRenderer(t *testing.T) {
	provider := &mockProvider{chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
		return gemini.ChatResponse{Content: "ok"}, nil
	}}
	svc := assistant.NewService(provider, newFakeSessions(), nil, nil, assistant.Options{
		SystemInstruction: "be concise",
	}, testLogger())

	_, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "x"})
	require.NoError(t, err)
	assert.Equal(t, "be concise", provider.lastChat.SystemInstruction)
}

func TestHistoryScopedByRepoRoot(t *testing.T) {
	provider := &mockProvider{
		chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{Content: "ok"}, nil
		},
	}
	sessions := newFakeSessions()
	svc := newService(provider, sessions, &fakePrompts{}, &fakeRepo{})
	first := t.TempDir()
	second := t.TempDir()

	_, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: first, Message: "one"})
	require.NoError(t, err)
	_, err = svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: second, Message: "two"})
	require.NoError(t, err)

	firstSession, ok := sessions.sessionFor(first)
	require.True(t, ok)
	secondSession, ok := sessions.sessionFor(second)
	require.True(t, ok)
	assert.NotEqual(t, firstSession.ID, secondSession.ID)

	firstHistory := sessions.historyFor(firstSession.ID)
	secondHistory := sessions.historyFor(secondSession.ID)
	require.Len(t, firstHistory, 2)
	require.Len(t, secondHistory, 2)
	assert.Equal(t, "one", firstHistory[0].Content)
	assert.Equal(t, "two", secondHistory[0].Content)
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
	sessions := newFakeSessions()
	svc := newService(provider, sessions, &fakePrompts{}, &fakeRepo{})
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
	assert.Equal(t, 4, got[2].Usage.TotalTokens)

	sess, ok := sessions.sessionFor(repoRoot)
	require.True(t, ok)
	history := sessions.historyFor(sess.ID)
	require.Len(t, history, 2)
	assert.Equal(t, "halo", history[0].Content)
	assert.Equal(t, "Halo", history[1].Content)
	assert.Equal(t, got[2].MessageID, history[1].ID)
}

func TestStreamValidation(t *testing.T) {
	svc := newService(&mockProvider{}, newFakeSessions(), &fakePrompts{}, &fakeRepo{})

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
	svc := newService(provider, newFakeSessions(), &fakePrompts{}, &fakeRepo{})

	events, err := svc.Stream(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "halo"})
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
	sessions := newFakeSessions()
	svc := newService(provider, sessions, &fakePrompts{}, &fakeRepo{})
	repoRoot := t.TempDir()

	events, err := svc.Stream(context.Background(), assistant.ChatInput{RepoRoot: repoRoot, Message: "halo"})
	require.NoError(t, err)

	got := collect(t, events)
	require.Len(t, got, 2)
	assert.Equal(t, assistant.EventToken, got[0].Type)
	assert.Equal(t, assistant.EventError, got[1].Type)
	require.NotNil(t, got[1].Err)
	assert.Equal(t, assistant.KindTimeout, got[1].Err.Kind)
	assert.Equal(t, 0, sessions.appendCalls)
}

func TestStreamAppendErrorDoesNotSendDone(t *testing.T) {
	provider := &mockProvider{
		streamFn: func(_ context.Context, _ gemini.ChatRequest) (<-chan gemini.StreamChunk, error) {
			return streamChunks(gemini.StreamChunk{Text: "ok"}), nil
		},
	}
	sessions := newFakeSessions()
	sessions.appendErr = errors.New("disk full")
	svc := newService(provider, sessions, &fakePrompts{}, &fakeRepo{})

	events, err := svc.Stream(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "halo"})
	require.NoError(t, err)

	got := collect(t, events)
	require.Len(t, got, 2)
	assert.Equal(t, assistant.EventToken, got[0].Type)
	assert.Equal(t, assistant.EventError, got[1].Type)
	require.NotNil(t, got[1].Err)
	assert.Equal(t, assistant.KindInternal, got[1].Err.Kind)
}

func TestStreamContextFilesReachPrompt(t *testing.T) {
	provider := &mockProvider{
		streamFn: func(_ context.Context, _ gemini.ChatRequest) (<-chan gemini.StreamChunk, error) {
			return streamChunks(gemini.StreamChunk{Text: "ok"}), nil
		},
	}
	repo := &fakeRepo{files: map[string]repository.FileContent{
		"main.go": {Path: "main.go", Content: "package main"},
	}}
	prompts := &fakePrompts{}
	svc := newService(provider, newFakeSessions(), prompts, repo)

	events, err := svc.Stream(context.Background(), assistant.ChatInput{
		RepoRoot: t.TempDir(), Message: "x", Files: []string{"main.go"},
	})
	require.NoError(t, err)
	collect(t, events)

	files := prompts.last().Files
	require.Len(t, files, 1)
	assert.Equal(t, "main.go", files[0].Path)
}

func TestServiceDefaults(t *testing.T) {
	provider := &mockProvider{
		chatFn: func(_ context.Context, _ gemini.ChatRequest) (gemini.ChatResponse, error) {
			return gemini.ChatResponse{Content: "ok"}, nil
		},
	}
	svc := assistant.NewService(provider, newFakeSessions(), nil, nil, assistant.Options{}, nil)

	out, err := svc.Chat(context.Background(), assistant.ChatInput{RepoRoot: t.TempDir(), Message: "halo"})

	require.NoError(t, err)
	assert.Equal(t, "ok", out.Content)
	assert.Empty(t, provider.lastChat.SystemInstruction)
}
