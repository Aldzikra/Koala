package gemini

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"google.golang.org/genai"
)

// Error codes returned by the Gemini adapter.
const (
	CodeRateLimited = "RATE_LIMITED"
	CodeProvider    = "PROVIDER_ERROR"
	CodeTimeout     = "TIMEOUT"
	CodeCanceled    = "CANCELED"
)

// Error is a classified Gemini/network error.
type Error struct {
	StatusCode int
	Code       string
	Message    string
	Retryable  bool
	Err        error
}

// Error implements error.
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

func classify(err error) *Error {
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

	if status, message, ok := apiError(err); ok {
		switch {
		case status == 429:
			return &Error{StatusCode: status, Code: CodeRateLimited, Message: fallback(message, "Gemini rate limit exceeded"), Retryable: true, Err: err}
		case status >= 500:
			return &Error{StatusCode: status, Code: CodeProvider, Message: fallback(message, "Gemini service unavailable"), Retryable: true, Err: err}
		default:
			return &Error{StatusCode: status, Code: CodeProvider, Message: fallback(message, "Gemini rejected the request"), Err: err}
		}
	}

	// Unknown transport failures are usually transient.
	return &Error{Code: CodeProvider, Message: "failed to reach Gemini", Retryable: true, Err: err}
}

func apiError(err error) (status int, message string, ok bool) {
	var ptr *genai.APIError
	if errors.As(err, &ptr) && ptr != nil {
		return ptr.Code, ptr.Message, true
	}
	var value genai.APIError
	if errors.As(err, &value) {
		return value.Code, value.Message, true
	}
	return 0, "", false
}

func isTimeout(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return false
}

func isRetryable(err error) bool {
	var classified *Error
	if errors.As(err, &classified) {
		return classified.Retryable
	}
	if status, _, ok := apiError(err); ok {
		return status == 429 || status >= 500
	}
	var netErr net.Error
	return errors.As(err, &netErr)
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

// Classify turns a transport error from any provider into an Error.
func Classify(err error) *Error { return classify(err) }
