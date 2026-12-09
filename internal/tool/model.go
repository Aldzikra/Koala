package tool

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aldzikra/koala/pkg/llm"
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
	Schema() *llm.Schema
	RequiresConfirmation() bool
	Run(ctx context.Context, args json.RawMessage) (Result, error)
}

// ArgsConfirmer is implemented by tools whose confirmation depends on arguments.
type ArgsConfirmer interface {
	NeedsConfirmation(args json.RawMessage) bool
}

// ExplicitApprover is implemented by tools with actions that must be confirmed
// even after the user has allowed every tool for this process.
type ExplicitApprover interface {
	RequiresExplicitApproval(args json.RawMessage) bool
}

// NeedsConfirmation reports whether running t with args needs user approval.
func NeedsConfirmation(t Tool, args json.RawMessage) bool {
	if c, ok := t.(ArgsConfirmer); ok {
		return c.NeedsConfirmation(args)
	}
	return t.RequiresConfirmation()
}

// RequiresExplicitApproval reports whether t and args demand a fresh
// confirmation regardless of the current permission mode.
func RequiresExplicitApproval(t Tool, args json.RawMessage) bool {
	if a, ok := t.(ExplicitApprover); ok {
		return a.RequiresExplicitApproval(args)
	}
	return false
}

// spec holds the static description of a tool.
type spec struct {
	name        string
	description string
	confirm     bool
	schema      *llm.Schema
}

func (s spec) Name() string               { return s.name }
func (s spec) Description() string        { return s.description }
func (s spec) RequiresConfirmation() bool { return s.confirm }
func (s spec) Schema() *llm.Schema        { return s.schema }

// decodeArgs decodes tool arguments and wraps parse failures the same way every
// strict tool does.
func decodeArgs[T any](raw json.RawMessage) (T, error) {
	var in T
	if err := json.Unmarshal(raw, &in); err != nil {
		return in, fmt.Errorf("invalid arguments: %w", err)
	}
	return in, nil
}

// decodeArgsLenient decodes best-effort arguments for tools that intentionally
// treat malformed input as a zero-value request.
func decodeArgsLenient[T any](raw json.RawMessage) T {
	var in T
	_ = json.Unmarshal(raw, &in)
	return in
}
