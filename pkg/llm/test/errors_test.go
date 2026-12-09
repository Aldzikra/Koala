package llm_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/llm"
)

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestClassify(t *testing.T) {
	classified := &llm.Error{Code: llm.CodeRateLimited, Message: "slow down"}
	tests := []struct {
		name      string
		err       error
		nilResult bool
		code      string
		retryable bool
	}{
		{name: "nil", err: nil, nilResult: true},
		{name: "already classified", err: fmt.Errorf("wrapped: %w", classified), code: llm.CodeRateLimited},
		{name: "context canceled", err: context.Canceled, code: llm.CodeCanceled},
		{name: "wrapped context canceled", err: fmt.Errorf("stop: %w", context.Canceled), code: llm.CodeCanceled},
		{name: "deadline exceeded", err: context.DeadlineExceeded, code: llm.CodeTimeout},
		{name: "wrapped deadline exceeded", err: fmt.Errorf("late: %w", context.DeadlineExceeded), code: llm.CodeTimeout},
		{name: "network timeout", err: timeoutError{}, code: llm.CodeTimeout},
		{name: "unknown transport", err: errors.New("connection reset"), code: llm.CodeProvider, retryable: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := llm.Classify(tc.err)
			if tc.nilResult {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.Equal(t, tc.code, got.Code)
			assert.Equal(t, tc.retryable, got.Retryable)
			if tc.name != "already classified" {
				assert.ErrorIs(t, got, tc.err)
			}
		})
	}

	assert.Same(t, classified, llm.Classify(classified))
	assert.Same(t, classified, llm.Classify(fmt.Errorf("wrapped: %w", classified)))
}

func TestStatusError(t *testing.T) {
	tests := []struct {
		status    int
		code      string
		retryable bool
	}{
		{status: 200, code: llm.CodeProvider},
		{status: 301, code: llm.CodeProvider},
		{status: 400, code: llm.CodeProvider},
		{status: 401, code: llm.CodeProvider},
		{status: 403, code: llm.CodeProvider},
		{status: 404, code: llm.CodeProvider},
		{status: 409, code: llm.CodeProvider},
		{status: 413, code: llm.CodeProvider},
		{status: 422, code: llm.CodeProvider},
		{status: 429, code: llm.CodeRateLimited, retryable: true},
		{status: 500, code: llm.CodeProvider, retryable: true},
		{status: 501, code: llm.CodeProvider, retryable: true},
		{status: 502, code: llm.CodeProvider, retryable: true},
		{status: 503, code: llm.CodeProvider, retryable: true},
		{status: 504, code: llm.CodeProvider, retryable: true},
	}

	for _, tc := range tests {
		t.Run(fmt.Sprintf("%d", tc.status), func(t *testing.T) {
			got := llm.StatusError(tc.status, "", nil)
			assert.Equal(t, tc.status, got.StatusCode)
			assert.Equal(t, tc.code, got.Code)
			assert.Equal(t, tc.retryable, got.Retryable)
			assert.Equal(t, fmt.Sprintf("the provider returned HTTP %d", tc.status), got.Message)
		})
	}
}

func TestStatusErrorMessage(t *testing.T) {
	assert.Equal(t, "custom failure", llm.StatusError(400, "  custom failure  ", nil).Message)
	assert.Equal(t, "the provider returned HTTP 418", llm.StatusError(418, "   ", nil).Message)
}

func TestErrorFormatting(t *testing.T) {
	assert.Equal(t, "gemini: boom", (&llm.Error{Message: "boom"}).Error())
	assert.Equal(t, "gemini: boom: inner", (&llm.Error{Message: "boom", Err: errors.New("inner")}).Error())
	assert.Equal(t, "gemini: inner", (&llm.Error{Err: errors.New("inner")}).Error())
}

func TestErrorUnwrapAndAs(t *testing.T) {
	inner := errors.New("inner")
	classified := &llm.Error{Code: llm.CodeTimeout, Message: "late", Err: inner}
	assert.ErrorIs(t, classified, inner)
	assert.Same(t, inner, classified.Unwrap())

	var target *llm.Error
	require.ErrorAs(t, fmt.Errorf("outer: %w", classified), &target)
	assert.Equal(t, llm.CodeTimeout, target.Code)
	assert.Equal(t, "late", target.Message)
}
