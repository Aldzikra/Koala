package assistant

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/utils"
)

// LLMProvider is the model-port consumed by the assistant service.
type LLMProvider interface {
	Chat(ctx context.Context, req gemini.ChatRequest) (gemini.ChatResponse, error)
	Stream(ctx context.Context, req gemini.ChatRequest) (<-chan gemini.StreamChunk, error)
}

// HistoryStore is the conversation-storage port consumed by the assistant
// service. M2 swaps the in-memory implementation for SQLite.
type HistoryStore interface {
	History(ctx context.Context, repoRoot string) ([]Message, error)
	Append(ctx context.Context, repoRoot string, messages ...Message) error
}

// Options configures assistant behavior.
type Options struct {
	Model             string
	SystemInstruction string
}

// Service orchestrates chat turns between the HTTP/CLI layer and Gemini.
type Service struct {
	provider          LLMProvider
	history           HistoryStore
	log               *slog.Logger
	model             string
	systemInstruction string
}

// NewService constructs the assistant service.
func NewService(provider LLMProvider, history HistoryStore, opts Options, log *slog.Logger) *Service {
	if history == nil {
		history = NewMemoryHistory()
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		provider:          provider,
		history:           history,
		log:               log,
		model:             opts.Model,
		systemInstruction: opts.SystemInstruction,
	}
}

// Chat handles a non-streaming turn.
func (s *Service) Chat(ctx context.Context, in ChatInput) (ChatOutput, error) {
	repoRoot, message, err := normalizeInput(in)
	if err != nil {
		return ChatOutput{}, err
	}

	history, err := s.history.History(ctx, repoRoot)
	if err != nil {
		return ChatOutput{}, &Error{Kind: KindInternal, Message: "failed to load session history", Err: err}
	}

	userMessage := Message{
		ID:        utils.NewID("msg"),
		Role:      RoleUser,
		Content:   message,
		CreatedAt: time.Now(),
	}
	response, err := s.provider.Chat(ctx, s.request(append(history, userMessage)))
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
	assistantMessage := Message{
		ID:        out.MessageID,
		Role:      RoleAssistant,
		Content:   out.Content,
		CreatedAt: time.Now(),
	}
	if err := s.history.Append(ctx, repoRoot, userMessage, assistantMessage); err != nil {
		return ChatOutput{}, &Error{Kind: KindInternal, Message: "failed to save session history", Err: err}
	}
	return out, nil
}

// Stream starts a streaming turn. Validation and history errors are returned
// synchronously; runtime failures arrive as EventError.
func (s *Service) Stream(ctx context.Context, in ChatInput) (<-chan Event, error) {
	repoRoot, message, err := normalizeInput(in)
	if err != nil {
		return nil, err
	}
	history, err := s.history.History(ctx, repoRoot)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Message: "failed to load session history", Err: err}
	}

	events := make(chan Event, 8)
	go s.runStream(ctx, repoRoot, message, history, events)
	return events, nil
}

func (s *Service) runStream(ctx context.Context, repoRoot, message string, history []Message, events chan<- Event) {
	defer close(events)

	userMessage := Message{
		ID:        utils.NewID("msg"),
		Role:      RoleUser,
		Content:   message,
		CreatedAt: time.Now(),
	}

	chunks, err := s.provider.Stream(ctx, s.request(append(history, userMessage)))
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
	assistantMessage := Message{
		ID:        out.MessageID,
		Role:      RoleAssistant,
		Content:   out.Content,
		CreatedAt: time.Now(),
	}
	if err := s.history.Append(ctx, repoRoot, userMessage, assistantMessage); err != nil {
		s.emit(ctx, events, errorEvent(&Error{Kind: KindInternal, Message: "failed to save session history", Err: err}))
		return
	}

	s.emit(ctx, events, Event{Type: EventDone, MessageID: out.MessageID, Usage: &out.Usage})
}

func (s *Service) emit(ctx context.Context, events chan<- Event, event Event) bool {
	select {
	case events <- event:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *Service) request(history []Message) gemini.ChatRequest {
	messages := make([]gemini.Message, 0, len(history))
	for _, message := range history {
		role := gemini.RoleUser
		if message.Role == RoleAssistant {
			role = gemini.RoleModel
		}
		messages = append(messages, gemini.Message{Role: role, Content: message.Content})
	}
	return gemini.ChatRequest{
		Model:             s.model,
		SystemInstruction: s.systemInstruction,
		Messages:          messages,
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
	repoRoot, absErr := filepath.Abs(repoRoot)
	if absErr != nil {
		return "", "", &Error{Kind: KindInternal, Message: "failed to resolve repository root", Err: absErr}
	}
	return repoRoot, message, nil
}

func fromGeminiUsage(usage gemini.Usage) Usage {
	return Usage{
		InputTokens:  usage.InputTokens,
		OutputTokens: usage.OutputTokens,
		TotalTokens:  usage.TotalTokens,
	}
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
