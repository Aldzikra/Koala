package session

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Store is the persistence port consumed by the session service.
type Store interface {
	Active(ctx context.Context, repoRoot string) (Session, bool, error)
	Create(ctx context.Context, repoRoot string) (Session, error)
	ArchiveActive(ctx context.Context, repoRoot string) error
	Messages(ctx context.Context, sessionID string) ([]Message, error)
	Append(ctx context.Context, sessionID string, messages ...Message) error
}

// Service implements the one-active-session-per-repository rule.
type Service struct {
	store Store
}

// NewService constructs the session service.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Current returns the active session for repoRoot, creating one when needed.
func (s *Service) Current(ctx context.Context, repoRoot string) (Session, error) {
	root, err := normalizeRepoRoot(repoRoot)
	if err != nil {
		return Session{}, err
	}
	if s.store == nil {
		return Session{}, &Error{Kind: KindInternal, Message: "session store is not configured"}
	}

	active, ok, err := s.store.Active(ctx, root)
	if err != nil {
		return Session{}, wrapInternal("failed to load active session", err)
	}
	if ok {
		return active, nil
	}
	created, err := s.store.Create(ctx, root)
	if err != nil {
		return Session{}, wrapInternal("failed to create session", err)
	}
	return created, nil
}

// Lookup returns the active session for repoRoot without creating one.
func (s *Service) Lookup(ctx context.Context, repoRoot string) (Session, bool, error) {
	root, err := normalizeRepoRoot(repoRoot)
	if err != nil {
		return Session{}, false, err
	}
	if s.store == nil {
		return Session{}, false, &Error{Kind: KindInternal, Message: "session store is not configured"}
	}
	active, ok, err := s.store.Active(ctx, root)
	if err != nil {
		return Session{}, false, wrapInternal("failed to load active session", err)
	}
	return active, ok, nil
}

// Snapshot returns the active session and its messages, creating the session
// when needed.
func (s *Service) Snapshot(ctx context.Context, repoRoot string) (Snapshot, error) {
	current, err := s.Current(ctx, repoRoot)
	if err != nil {
		return Snapshot{}, err
	}
	messages, err := s.History(ctx, current.ID)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Session: current, Messages: messages}, nil
}

// History returns the persisted messages for sessionID.
func (s *Service) History(ctx context.Context, sessionID string) ([]Message, error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, &Error{Kind: KindValidation, Message: "session id is required"}
	}
	if s.store == nil {
		return nil, &Error{Kind: KindInternal, Message: "session store is not configured"}
	}
	messages, err := s.store.Messages(ctx, sessionID)
	if err != nil {
		return nil, wrapInternal("failed to load session history", err)
	}
	return messages, nil
}

// Append persists messages for sessionID.
func (s *Service) Append(ctx context.Context, sessionID string, messages ...Message) error {
	if strings.TrimSpace(sessionID) == "" {
		return &Error{Kind: KindValidation, Message: "session id is required"}
	}
	if s.store == nil {
		return &Error{Kind: KindInternal, Message: "session store is not configured"}
	}
	if err := s.store.Append(ctx, sessionID, messages...); err != nil {
		return wrapInternal("failed to append session messages", err)
	}
	return nil
}

// Clear archives the current session and starts a new one.
func (s *Service) Clear(ctx context.Context, repoRoot string) (Session, error) {
	root, err := normalizeRepoRoot(repoRoot)
	if err != nil {
		return Session{}, err
	}
	if s.store == nil {
		return Session{}, &Error{Kind: KindInternal, Message: "session store is not configured"}
	}

	if err := s.store.ArchiveActive(ctx, root); err != nil {
		return Session{}, wrapInternal("failed to archive session", err)
	}
	created, err := s.store.Create(ctx, root)
	if err != nil {
		return Session{}, wrapInternal("failed to create session", err)
	}
	return created, nil
}

// ErrorKind maps to the public error codes in docs/API.md.
type ErrorKind string

const (
	// KindValidation is invalid input.
	KindValidation ErrorKind = "VALIDATION_ERROR"
	// KindNotFound is a missing resource.
	KindNotFound ErrorKind = "NOT_FOUND"
	// KindInternal is a Koala-side failure.
	KindInternal ErrorKind = "INTERNAL_ERROR"
)

// Error is a session error with a stable public kind.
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

func wrapInternal(message string, err error) error {
	if err == nil {
		return nil
	}
	return &Error{Kind: KindInternal, Message: message, Err: err}
}

func normalizeRepoRoot(repoRoot string) (string, error) {
	root := strings.TrimSpace(repoRoot)
	if root == "" {
		root = "."
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", &Error{Kind: KindValidation, Message: "invalid repository root", Err: err}
	}
	return filepath.Clean(abs), nil
}

// IsNotFound reports whether err is a session not-found error.
func IsNotFound(err error) bool {
	var sessionErr *Error
	return errors.As(err, &sessionErr) && sessionErr.Kind == KindNotFound
}
