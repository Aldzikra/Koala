package assistant

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aldzikra/koala/internal/prompt"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/internal/session"
	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/utils"
)

const (
	defaultMaxTreeBytes    = 16 << 10
	defaultMaxContextBytes = 256 << 10
	defaultMaxContextFiles = 20
)

// LLMProvider is the model-port consumed by the assistant service.
type LLMProvider interface {
	Chat(ctx context.Context, req gemini.ChatRequest) (gemini.ChatResponse, error)
	Stream(ctx context.Context, req gemini.ChatRequest) (<-chan gemini.StreamChunk, error)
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

// Service orchestrates chat turns between the HTTP/CLI layer and Gemini.
type Service struct {
	provider LLMProvider
	sessions SessionStore
	prompts  PromptRenderer
	repo     RepoContext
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
	sess, history, systemInstruction, err := s.prepare(ctx, repoRoot, in.Files)
	if err != nil {
		return ChatOutput{}, err
	}

	userMessage := s.newMessage(sess.ID, session.RoleUser, message)
	response, err := s.provider.Chat(ctx, s.request(history, userMessage, systemInstruction))
	if err != nil {
		return ChatOutput{}, providerError(err)
	}
	if strings.TrimSpace(response.Content) == "" {
		return ChatOutput{}, &Error{Kind: KindProvider, Message: "Gemini returned an empty response"}
	}

	out := ChatOutput{
		MessageID: utils.NewID("msg"),
		Content:   response.Content,
		Usage:     fromGeminiUsage(response.Usage),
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
	sess, history, systemInstruction, err := s.prepare(ctx, repoRoot, in.Files)
	if err != nil {
		return nil, err
	}

	events := make(chan Event, 8)
	go s.runStream(ctx, sess, message, history, systemInstruction, events)
	return events, nil
}

func (s *Service) runStream(
	ctx context.Context,
	sess session.Session,
	message string,
	history []session.Message,
	systemInstruction string,
	events chan<- Event,
) {
	defer close(events)

	userMessage := s.newMessage(sess.ID, session.RoleUser, message)
	chunks, err := s.provider.Stream(ctx, s.request(history, userMessage, systemInstruction))
	if err != nil {
		s.emit(ctx, events, errorEvent(providerError(err)))
		return
	}

	var content strings.Builder
	var usage Usage
	for chunk := range chunks {
		if chunk.Err != nil {
			if ctx.Err() != nil {
				return
			}
			s.emit(ctx, events, errorEvent(providerError(chunk.Err)))
			return
		}
		if chunk.Usage != nil {
			usage = fromGeminiUsage(*chunk.Usage)
		}
		if chunk.Text == "" {
			continue
		}
		content.WriteString(chunk.Text)
		if !s.emit(ctx, events, Event{Type: EventToken, Text: chunk.Text}) {
			return
		}
	}
	if ctx.Err() != nil {
		return
	}

	out := ChatOutput{
		MessageID: utils.NewID("msg"),
		Content:   content.String(),
		Usage:     usage,
	}
	assistantMessage := s.newMessage(sess.ID, session.RoleAssistant, out.Content)
	assistantMessage.ID = out.MessageID
	assistantMessage.InputTokens = out.Usage.InputTokens
	assistantMessage.OutputTokens = out.Usage.OutputTokens

	if err := s.sessions.Append(ctx, sess.ID, userMessage, assistantMessage); err != nil {
		s.emit(ctx, events, errorEvent(sessionFailure(err, "failed to save session history")))
		return
	}

	s.emit(ctx, events, Event{Type: EventDone, MessageID: out.MessageID, Usage: &out.Usage})
}

// prepare loads the active session and builds the system instruction from the
// repository tree and any requested files.
func (s *Service) prepare(ctx context.Context, repoRoot string, files []string) (session.Session, []session.Message, string, error) {
	if s.sessions == nil {
		return session.Session{}, nil, "", &Error{Kind: KindInternal, Message: "session store is not configured"}
	}

	sess, err := s.sessions.Current(ctx, repoRoot)
	if err != nil {
		return session.Session{}, nil, "", sessionFailure(err, "failed to load session")
	}
	history, err := s.sessions.History(ctx, sess.ID)
	if err != nil {
		return session.Session{}, nil, "", sessionFailure(err, "failed to load session history")
	}

	data, err := s.promptData(ctx, repoRoot, files)
	if err != nil {
		return session.Session{}, nil, "", err
	}

	instruction := s.options.SystemInstruction
	if s.prompts != nil {
		instruction, err = s.prompts.Render(ctx, data)
		if err != nil {
			return session.Session{}, nil, "", &Error{Kind: KindInternal, Message: "failed to render system prompt", Err: err}
		}
	}
	return sess, history, instruction, nil
}

func (s *Service) promptData(ctx context.Context, repoRoot string, files []string) (prompt.Data, error) {
	data := prompt.Data{
		RepoName: filepath.Base(repoRoot),
		RepoRoot: repoRoot,
		Date:     s.options.Now().Format("2006-01-02"),
	}

	if s.repo != nil {
		tree, err := s.repo.Tree(ctx, repoRoot)
		if err != nil {
			return prompt.Data{}, &Error{Kind: KindInternal, Message: "failed to build repository tree", Err: err}
		}
		data.Tree = truncateTree(tree.String(), s.options.MaxTreeBytes, tree.Truncated)
	}

	fileContents, err := s.readContextFiles(ctx, repoRoot, files)
	if err != nil {
		return prompt.Data{}, err
	}
	data.Files = fileContents
	return data, nil
}

func (s *Service) readContextFiles(ctx context.Context, repoRoot string, files []string) ([]prompt.File, error) {
	if len(files) == 0 {
		return nil, nil
	}
	if s.repo == nil {
		return nil, &Error{Kind: KindInternal, Message: "repository context is not configured"}
	}
	if len(files) > s.options.MaxContextFiles {
		return nil, &Error{
			Kind:    KindValidation,
			Message: fmt.Sprintf("at most %d context files are allowed", s.options.MaxContextFiles),
		}
	}

	seen := make(map[string]bool, len(files))
	var (
		out   []prompt.File
		total int
	)
	for _, raw := range files {
		requested := strings.TrimSpace(raw)
		if requested == "" || seen[requested] {
			continue
		}
		seen[requested] = true

		content, err := s.repo.ReadFile(ctx, repoRoot, requested)
		if err != nil {
			return nil, &Error{
				Kind:    KindValidation,
				Message: fmt.Sprintf("cannot read context file %q: %v", requested, err),
				Err:     err,
			}
		}
		total += len(content.Content)
		if total > s.options.MaxContextBytes {
			return nil, &Error{
				Kind:    KindValidation,
				Message: "repository context is too large; include fewer or smaller files",
			}
		}
		out = append(out, prompt.File{
			Path:      content.Path,
			Content:   content.Content,
			Truncated: content.Truncated,
		})
	}
	return out, nil
}

func (s *Service) emit(ctx context.Context, events chan<- Event, event Event) bool {
	select {
	case events <- event:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *Service) request(history []session.Message, userMessage session.Message, systemInstruction string) gemini.ChatRequest {
	all := make([]session.Message, 0, len(history)+1)
	all = append(all, history...)
	all = append(all, userMessage)

	messages := make([]gemini.Message, 0, len(all))
	for _, message := range all {
		role := gemini.RoleUser
		if message.Role == session.RoleAssistant {
			role = gemini.RoleModel
		}
		messages = append(messages, gemini.Message{Role: role, Content: message.Content})
	}
	return gemini.ChatRequest{
		Model:             s.options.Model,
		SystemInstruction: systemInstruction,
		Messages:          messages,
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

func normalizeInput(in ChatInput) (repoRoot, message string, err error) {
	message = strings.TrimSpace(in.Message)
	if message == "" {
		return "", "", &Error{Kind: KindValidation, Message: "message is required"}
	}

	repoRoot = strings.TrimSpace(in.RepoRoot)
	if repoRoot == "" {
		repoRoot = "."
	}
	abs, absErr := filepath.Abs(repoRoot)
	if absErr != nil {
		return "", "", &Error{Kind: KindInternal, Message: "failed to resolve repository root", Err: absErr}
	}
	abs = filepath.Clean(abs)

	info, statErr := os.Stat(abs)
	if statErr != nil || !info.IsDir() {
		return "", "", &Error{Kind: KindValidation, Message: "repository root is not a directory", Err: statErr}
	}
	return abs, message, nil
}

func truncateTree(tree string, maxBytes int, alreadyTruncated bool) string {
	if len(tree) <= maxBytes {
		if alreadyTruncated {
			return tree + "... (tree truncated)\n"
		}
		return tree
	}
	return truncateUTF8(tree, maxBytes) + "... (tree truncated)\n"
}

func truncateUTF8(value string, maxBytes int) string {
	if len(value) <= maxBytes {
		return value
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut]
}

func fromGeminiUsage(usage gemini.Usage) Usage {
	return Usage{
		InputTokens:  usage.InputTokens,
		OutputTokens: usage.OutputTokens,
		TotalTokens:  usage.TotalTokens,
	}
}

func sessionFailure(err error, message string) *Error {
	var sessionErr *session.Error
	if errors.As(err, &sessionErr) {
		if sessionErr.Kind == session.KindValidation {
			return &Error{Kind: KindValidation, Message: sessionErr.Message, Err: err}
		}
		return &Error{Kind: KindInternal, Message: message, Err: err}
	}
	return &Error{Kind: KindInternal, Message: message, Err: err}
}

func providerError(err error) *Error {
	if err == nil {
		return nil
	}
	var geminiErr *gemini.Error
	if errors.As(err, &geminiErr) {
		switch geminiErr.Code {
		case gemini.CodeRateLimited:
			return &Error{Kind: KindRateLimited, Message: geminiErr.Message, Err: err}
		case gemini.CodeTimeout:
			return &Error{Kind: KindTimeout, Message: geminiErr.Message, Err: err}
		case gemini.CodeCanceled:
			return &Error{Kind: KindInternal, Message: "request canceled", Err: err}
		default:
			return &Error{Kind: KindProvider, Message: geminiErr.Message, Err: err}
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: KindTimeout, Message: "Gemini request timed out", Err: err}
	}
	return &Error{Kind: KindProvider, Message: "Gemini request failed", Err: err}
}

func errorEvent(err *Error) Event {
	return Event{Type: EventError, Err: err}
}

// ErrorKind maps to the public error codes in docs/API.md.
type ErrorKind string

const (
	// KindValidation is invalid user input.
	KindValidation ErrorKind = "VALIDATION_ERROR"
	// KindRateLimited is a Gemini 429.
	KindRateLimited ErrorKind = "RATE_LIMITED"
	// KindProvider is any other Gemini failure.
	KindProvider ErrorKind = "PROVIDER_ERROR"
	// KindTimeout is an expired request context or Gemini timeout.
	KindTimeout ErrorKind = "TIMEOUT"
	// KindInternal is a Koala-side failure.
	KindInternal ErrorKind = "INTERNAL_ERROR"
)

// Error is a service error with a stable public kind.
type Error struct {
	Kind    ErrorKind
	Message string
	Err     error
}

// Error implements error.
func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Message
}

// Unwrap exposes the underlying error.
func (e *Error) Unwrap() error { return e.Err }
