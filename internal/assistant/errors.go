package assistant

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/aldzikra/koala/internal/session"
	"github.com/aldzikra/koala/pkg/llm"
)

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

func fromLLMUsage(usage llm.Usage) Usage {
	return Usage{
		InputTokens:  usage.InputTokens,
		OutputTokens: usage.OutputTokens,
		TotalTokens:  usage.TotalTokens,
	}
}

func (u *Usage) add(other Usage) {
	u.InputTokens += other.InputTokens
	u.OutputTokens += other.OutputTokens
	u.TotalTokens += other.TotalTokens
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
	var geminiErr *llm.Error
	if errors.As(err, &geminiErr) {
		switch geminiErr.Code {
		case llm.CodeRateLimited:
			return &Error{Kind: KindRateLimited, Message: geminiErr.Message, Err: err}
		case llm.CodeTimeout:
			return &Error{Kind: KindTimeout, Message: geminiErr.Message, Err: err}
		case llm.CodeCanceled:
			return &Error{Kind: KindInternal, Message: "request canceled", Err: err}
		default:
			return &Error{Kind: KindProvider, Message: geminiErr.Message, Err: err}
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: KindTimeout, Message: "the model request timed out", Err: err}
	}
	return &Error{Kind: KindProvider, Message: "the model request failed", Err: err}
}

func errorEvent(err *Error) Event {
	return Event{Type: EventError, Err: err}
}

// ErrorKind maps to the public error codes in docs/API.md.
type ErrorKind string

const (
	// KindValidation is invalid user input.
	KindValidation ErrorKind = "VALIDATION_ERROR"
	// KindRateLimited is a provider 429.
	KindRateLimited ErrorKind = "RATE_LIMITED"
	// KindProvider is any other provider failure.
	KindProvider ErrorKind = "PROVIDER_ERROR"
	// KindTimeout is an expired request context or provider timeout.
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
