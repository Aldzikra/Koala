package gemini

import (
	"errors"
	"net"
	"strings"

	"google.golang.org/genai"

	"github.com/aldzikra/koala/pkg/llm"
)

// classify maps Gemini SDK and transport errors onto the neutral error type.
func classify(err error) *llm.Error {
	if err == nil {
		return nil
	}

	var classified *llm.Error
	if errors.As(err, &classified) {
		return classified
	}

	if status, message, ok := apiError(err); ok {
		switch {
		case status == 429:
			return &llm.Error{StatusCode: status, Code: llm.CodeRateLimited, Message: fallback(message, "Gemini rate limit exceeded"), Retryable: true, Err: err}
		case status >= 500:
			return &llm.Error{StatusCode: status, Code: llm.CodeProvider, Message: fallback(message, "Gemini service unavailable"), Retryable: true, Err: err}
		default:
			return &llm.Error{StatusCode: status, Code: llm.CodeProvider, Message: fallback(message, "Gemini rejected the request"), Err: err}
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
	var classified *llm.Error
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
