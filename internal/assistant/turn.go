package assistant

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aldzikra/koala/internal/tool"
	"github.com/aldzikra/koala/pkg/llm"
)

func (s *Service) executeTurn(ctx context.Context, req llm.ChatRequest) (string, Usage, error) {
	var totalUsage Usage

	for range maxToolIterations {
		resp, err := s.provider.Chat(ctx, req)
		if err != nil {
			return "", totalUsage, err
		}
		totalUsage.add(fromLLMUsage(resp.Usage))

		if len(resp.FunctionCalls) == 0 {
			return resp.Content, totalUsage, nil
		}

		req.Messages = append(req.Messages,
			llm.Message{Role: llm.RoleAssistant, Content: resp.Content, FunctionCalls: resp.FunctionCalls},
			llm.Message{Role: llm.RoleUser, FunctionResponses: s.runTools(ctx, resp.FunctionCalls, nil)},
		)
	}

	return "", totalUsage, fmt.Errorf("exceeded maximum tool loop iterations (%d)", maxToolIterations)
}

// runTools executes the requested calls in order. events may be nil.
func (s *Service) runTools(ctx context.Context, calls []llm.ToolCall, events chan<- Event) []llm.ToolResult {
	responses := make([]llm.ToolResult, 0, len(calls))
	for _, call := range calls {
		args, err := json.Marshal(call.Args)
		if err != nil || call.Args == nil {
			args = json.RawMessage("{}")
		}
		if events != nil {
			s.emit(ctx, events, Event{Type: EventToolCall, ToolID: call.ID, Tool: call.Name, Args: args})
		}

		res := s.runTool(ctx, call.Name, args)
		response := map[string]any{"content": res.Content}
		if res.Error != "" {
			response["error"] = res.Error
		}
		if res.Truncated {
			response["truncated"] = true
		}
		responses = append(responses, llm.ToolResult{ID: call.ID, Name: call.Name, Response: response})

		if events != nil {
			text := res.Content
			if res.Error != "" {
				text = res.Error
			}
			s.emit(ctx, events, Event{Type: EventToolResult, ToolID: call.ID, Tool: call.Name, Text: text, Truncated: res.Truncated, Failed: res.Error != ""})
		}
	}
	return responses
}

func (s *Service) runTool(ctx context.Context, name string, args json.RawMessage) tool.Result {
	if s.tools == nil {
		return tool.Result{Error: "tool executor not configured"}
	}
	t, ok := s.tools.Get(name)
	if !ok {
		return tool.Result{Error: "tool not found: " + name}
	}
	if tool.NeedsConfirmation(t, args) &&
		(s.options.ConfirmationPrompt == nil || !s.options.ConfirmationPrompt(ctx, name, args)) {
		return tool.Result{Error: "not approved by the user"}
	}
	if err := ctx.Err(); err != nil {
		return tool.Result{Error: err.Error()}
	}
	res, err := s.tools.Execute(ctx, name, args)
	if err != nil {
		res.Error = err.Error()
	}
	return res
}
