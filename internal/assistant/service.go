package assistant

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/aldzikra/koala/internal/prompt"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/internal/session"
	"github.com/aldzikra/koala/internal/tool"
	"github.com/aldzikra/koala/pkg/llm"
	"github.com/aldzikra/koala/pkg/utils"
)

// ToolExecutor defines the tool port consumed by the assistant service.
type ToolExecutor interface {
	Declarations() []llm.ToolDeclaration
	Execute(ctx context.Context, name string, args json.RawMessage) (tool.Result, error)
	Get(name string) (tool.Tool, bool)
}

const (
	defaultMaxTreeBytes    = 16 << 10
	defaultMaxContextBytes = 256 << 10
	defaultMaxContextFiles = 20

	maxToolIterations = 25
)

// LLMProvider is the model-port consumed by the assistant service.
type LLMProvider interface {
	Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error)
	Stream(ctx context.Context, req llm.ChatRequest) (<-chan llm.StreamChunk, error)
}

// SessionStore is the persistence port consumed by the assistant service.
type SessionStore interface {
	Current(ctx context.Context, repoRoot string) (session.Session, error)
	History(ctx context.Context, sessionID string) ([]session.Message, error)
	Append(ctx context.Context, sessionID string, messages ...session.Message) error
}

// PromptRenderer builds the system instruction for a turn.
type PromptRenderer interface {
	Render(ctx context.Context, data prompt.Data) (string, error)
}

// RepoContext supplies read-only repository context.
type RepoContext interface {
	Tree(ctx context.Context, root string) (repository.Tree, error)
	ReadFile(ctx context.Context, root, path string) (repository.FileContent, error)
}

// Options configures assistant behavior.
type Options struct {
	Model string
	// SystemInstruction is used when no PromptRenderer is configured.
	SystemInstruction string
	MaxTreeBytes      int
	MaxContextBytes   int
	MaxContextFiles   int
	Tools             ToolExecutor
	// ConfirmationPrompt approves tools that change state. When nil they are
	// always refused.
	ConfirmationPrompt func(ctx context.Context, toolName string, args json.RawMessage) bool
	// ToolRoot is the repository the tools operate on. Turns for any other
	// repository run without tools.
	ToolRoot string
	// Now is injectable for tests; it defaults to time.Now.
	Now func() time.Time
}

func (o Options) withDefaults() Options {
	if o.MaxTreeBytes <= 0 {
		o.MaxTreeBytes = defaultMaxTreeBytes
	}
	if o.MaxContextBytes <= 0 {
		o.MaxContextBytes = defaultMaxContextBytes
	}
	if o.MaxContextFiles <= 0 {
		o.MaxContextFiles = defaultMaxContextFiles
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}

// Service orchestrates chat turns between the HTTP/CLI layer and the model.
type Service struct {
	provider LLMProvider
	sessions SessionStore
	prompts  PromptRenderer
	repo     RepoContext
	tools    ToolExecutor
	log      *slog.Logger
	options  Options
}

// NewService constructs the assistant service.
func NewService(
	provider LLMProvider,
	sessions SessionStore,
	prompts PromptRenderer,
	repo RepoContext,
	options Options,
	log *slog.Logger,
) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		provider: provider,
		sessions: sessions,
		prompts:  prompts,
		repo:     repo,
		tools:    options.Tools,
		log:      log,
		options:  options.withDefaults(),
	}
}

// Chat handles a non-streaming turn.
func (s *Service) Chat(ctx context.Context, in ChatInput) (ChatOutput, error) {
	repoRoot, message, err := normalizeInput(in)
	if err != nil {
		return ChatOutput{}, err
	}
	ctx = tool.WithUserMessage(ctx, message)
	sess, history, systemInstruction, err := s.prepare(ctx, repoRoot, in.Files)
	if err != nil {
		return ChatOutput{}, err
	}

	userMessage := s.newMessage(sess.ID, session.RoleUser, message)
	content, usage, err := s.executeTurn(ctx, s.request(history, userMessage, systemInstruction, s.toolsOff(in, repoRoot)))
	if err != nil {
		return ChatOutput{}, providerError(err)
	}
	if strings.TrimSpace(content) == "" {
		return ChatOutput{}, &Error{Kind: KindProvider, Message: "the model returned an empty response"}
	}

	out := ChatOutput{
		MessageID: utils.NewID("msg"),
		Content:   content,
		Usage:     usage,
	}
	assistantMessage := s.newMessage(sess.ID, session.RoleAssistant, out.Content)
	assistantMessage.ID = out.MessageID
	assistantMessage.InputTokens = out.Usage.InputTokens
	assistantMessage.OutputTokens = out.Usage.OutputTokens

	if err := s.sessions.Append(ctx, sess.ID, userMessage, assistantMessage); err != nil {
		return ChatOutput{}, sessionFailure(err, "failed to save session history")
	}
	return out, nil
}

// Stream starts a streaming turn. Validation, session, and prompt errors are
// returned synchronously; runtime failures arrive as EventError.
func (s *Service) Stream(ctx context.Context, in ChatInput) (<-chan Event, error) {
	repoRoot, message, err := normalizeInput(in)
	if err != nil {
		return nil, err
	}
	ctx = tool.WithUserMessage(ctx, message)
	sess, history, systemInstruction, err := s.prepare(ctx, repoRoot, in.Files)
	if err != nil {
		return nil, err
	}

	// Unbuffered so a confirmation prompt never overtakes earlier events.
	events := make(chan Event)
	userMessage := s.newMessage(sess.ID, session.RoleUser, message)
	req := s.request(history, userMessage, systemInstruction, s.toolsOff(in, repoRoot))
	go s.runStream(ctx, sess, userMessage, req, events)
	return events, nil
}

func (s *Service) toolsOff(in ChatInput, repoRoot string) bool {
	return in.DisableTools || (s.options.ToolRoot != "" && s.options.ToolRoot != repoRoot)
}

func (s *Service) emit(ctx context.Context, events chan<- Event, event Event) bool {
	select {
	case events <- event:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *Service) newMessage(sessionID string, role session.Role, content string) session.Message {
	return session.Message{
		ID:        utils.NewID("msg"),
		SessionID: sessionID,
		Role:      role,
		Content:   content,
		CreatedAt: s.options.Now().UTC(),
	}
}
