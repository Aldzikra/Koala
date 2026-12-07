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

// ArgsConfirmer is implemented by tools whose confirmation depends on arguments.
type ArgsConfirmer interface {
	NeedsConfirmation(args json.RawMessage) bool
}

// NeedsConfirmation reports whether running t with args needs user approval.
func NeedsConfirmation(t Tool, args json.RawMessage) bool {
	if c, ok := t.(ArgsConfirmer); ok {
		return c.NeedsConfirmation(args)
	}
	return t.RequiresConfirmation()
}
