package tool

import (
	"context"
	"encoding/json"

	"github.com/aldzikra/koala/pkg/gemini"
)

// Result represents the outcome of a tool execution.
type Result struct {
	Content   string `json:"content"`
	Truncated bool   `json:"truncated,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Tool defines the interface for all AI-callable tools.
type Tool interface {
	Name() string
	Description() string
	Schema() *gemini.Schema
	RequiresConfirmation() bool
	Run(ctx context.Context, args json.RawMessage) (Result, error)
}
