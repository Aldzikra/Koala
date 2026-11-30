// Package response implements Koala's standard HTTP response envelope.
package response

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aldzikra/koala/pkg/validator"
)

// RequestIDKey is the gin context key used for the request identifier.
const RequestIDKey = "request_id"

// Error codes from docs/API.md.
const (
	CodeValidation   = "VALIDATION_ERROR"
	CodeUnauthorized = "UNAUTHORIZED"
	CodeNotFound     = "NOT_FOUND"
	CodeConfirmation = "CONFIRMATION_REQUIRED"
	CodeRateLimited  = "RATE_LIMITED"
	CodeProvider     = "PROVIDER_ERROR"
	CodeTimeout      = "TIMEOUT"
	CodeInternal     = "INTERNAL_ERROR"
)

// Meta carries response metadata.
type Meta struct {
	RequestID string `json:"request_id,omitempty"`
}

// Envelope is the standard success/error response body.
type Envelope struct {
	Data  any          `json:"data,omitempty"`
	Error *ErrorDetail `json:"error,omitempty"`
	Meta  Meta         `json:"meta"`
}

// ErrorDetail is the public error payload.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

// APIError is an error that carries an HTTP status and public error code.
// Handlers may return it directly from service-to-handler mappings.
type APIError struct {
	Status  int
	Code    string
	Message string
	Details any
	Err     error
}

// Error implements error.
func (e *APIError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Message
}

// Unwrap exposes the underlying error.
func (e *APIError) Unwrap() error { return e.Err }

// NewAPIError builds an APIError.
func NewAPIError(status int, code, message string, details any) *APIError {
	return &APIError{Status: status, Code: code, Message: message, Details: details}
}

// RequestID returns the request ID attached by middleware.RequestID.
func RequestID(c *gin.Context) string {
	if c == nil {
		return ""
	}
	return c.GetString(RequestIDKey)
}

// OK writes a 200 success envelope.
func OK(c *gin.Context, data any) {
	write(c, http.StatusOK, Envelope{Data: data, Meta: metaFor(c)})
}

// Created writes a 201 success envelope.
func Created(c *gin.Context, data any) {
	write(c, http.StatusCreated, Envelope{Data: data, Meta: metaFor(c)})
}

// NoContent writes a 204 response without a body.
func NoContent(c *gin.Context) {
	c.Status(http.StatusNoContent)
}

// Error writes an error envelope. Unknown errors become a generic 500 so
// internal details never leak to clients.
func Error(c *gin.Context, err error) {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		write(c, apiErr.Status, Envelope{
			Error: &ErrorDetail{Code: apiErr.Code, Message: apiErr.Message, Details: apiErr.Details},
			Meta:  metaFor(c),
		})
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		write(c, http.StatusGatewayTimeout, Envelope{
			Error: &ErrorDetail{Code: CodeTimeout, Message: "request timed out"},
			Meta:  metaFor(c),
		})
		return
	}
	write(c, http.StatusInternalServerError, Envelope{
		Error: &ErrorDetail{Code: CodeInternal, Message: "internal server error"},
		Meta:  metaFor(c),
	})
}

// ValidationError writes a 400 validation envelope for a binding error.
func ValidationError(c *gin.Context, err error) {
	fields := validator.Fields(err)
	msg := validator.FirstMessage(fields)
	var details any
	if len(fields) > 0 {
		details = fields
	}
	write(c, http.StatusBadRequest, Envelope{
		Error: &ErrorDetail{Code: CodeValidation, Message: msg, Details: details},
		Meta:  metaFor(c),
	})
}

// AbortWithError writes an error envelope and aborts the request.
func AbortWithError(c *gin.Context, err error) {
	Error(c, err)
	c.Abort()
}

func write(c *gin.Context, status int, body Envelope) {
	c.JSON(status, body)
}

func metaFor(c *gin.Context) Meta {
	return Meta{RequestID: RequestID(c)}
}
