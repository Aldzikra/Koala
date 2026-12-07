package llm

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
)

// Error codes shared by every provider adapter.
const (
	CodeRateLimited = "RATE_LIMITED"
	CodeProvider    = "PROVIDER_ERROR"
	CodeTimeout     = "TIMEOUT"
	CodeCanceled    = "CANCELED"
)

// Error is a classified provider or network error.
type Error struct {
	StatusCode int
	Code       string
	Message    string
	Retryable  bool
	Err        error
}

// Error implements error. The "gemini:" prefix is kept for compatibility with
// messages printed by earlier releases; callers should use Code and Message.
func (e *Error) Error() string {
	if e.Err != nil && e.Message == "" {
		return fmt.Sprintf("gemini: %v", e.Err)
	}
	if e.Err != nil {
		return fmt.Sprintf("gemini: %s: %v", e.Message, e.Err)
	}
	return "gemini: " + e.Message
}

// Unwrap exposes the original error.
func (e *Error) Unwrap() error { return e.Err }

// Classify turns a transport error into an Error. Provider adapters should
// classify their own SDK errors before falling back to this function.
func Classify(err error) *Error {
	if err == nil {
		return nil
	}

	var classified *Error
	if errors.As(err, &classified) {
		return classified
	}

	if errors.Is(err, context.Canceled) {
		return &Error{Code: CodeCanceled, Message: "request canceled", Err: err}
	}
	if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
		return &Error{Code: CodeTimeout, Message: "Gemini request timed out", Err: err}
	}

	// Unknown transport failures are usually transient. The legacy message is
	// intentionally unchanged so existing output stays identical.
	return &Error{Code: CodeProvider, Message: "failed to reach Gemini", Retryable: true, Err: err}
}

func isTimeout(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return false
}

func fallback(value, fallbackValue string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallbackValue
	}
	return value
}

// StatusError classifies an HTTP failure from any provider.
func StatusError(status int, message string, err error) *Error {
	out := &Error{StatusCode: status, Code: CodeProvider, Message: fallback(message, fmt.Sprintf("the provider returned HTTP %d", status)), Err: err}
	switch {
	case status == 429:
		out.Code, out.Retryable = CodeRateLimited, true
	case status >= 500:
		out.Retryable = true
	}
	return out
}
