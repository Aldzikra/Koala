package gemini

import (
	"errors"
	"net"
	"strings"

	"google.golang.org/genai"

	"github.com/aldzikra/koala/pkg/llm"
)

// Deprecated aliases kept for one refactor commit. Callers should use pkg/llm.
type Error = llm.Error

const (
	CodeRateLimited = llm.CodeRateLimited
	CodeProvider    = llm.CodeProvider
	CodeTimeout     = llm.CodeTimeout
	CodeCanceled    = llm.CodeCanceled
)

// Classify is the neutral classifier; Gemini errors are mapped by classify.
func Classify(err error) *Error { return classify(err) }

// StatusError classifies an HTTP failure.
func StatusError(status int, message string, err error) *Error {
	return llm.StatusError(status, message, err)
}

func classify(err error) *Error {
	if err == nil {
		return nil
	}

	var classified *Error
	if errors.As(err, &classified) {
		return classified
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

	return llm.Classify(err)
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
