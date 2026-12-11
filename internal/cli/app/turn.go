package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/internal/provider"
	"github.com/aldzikra/koala/internal/tool"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
)

const maxCommitDiffBytes = 100 << 10

// Stream starts one assistant turn.
func (a *App) Stream(ctx context.Context, in assistant.ChatInput) (<-chan assistant.Event, error) {
	return a.Assistant.Stream(ctx, in)
}

// GenerateCommitMessage asks the model for a conventional commit message.
func GenerateCommitMessage(ctx context.Context, cfg *config.Config, diff string) (string, error) {
	if err := cfg.ValidateForChat(); err != nil {
		return "", err
	}
	client, err := provider.New(ctx, cfg)
	if err != nil {
		return "", err
	}
	diff = git.MaskSecrets(diff)
	if len(diff) > maxCommitDiffBytes {
		diff = strings.ToValidUTF8(diff[:maxCommitDiffBytes], "") + "\n(diff truncated)"
	}
	resp, err := client.Chat(ctx, llm.ChatRequest{
		SystemInstruction: "Write a concise conventional commit message (feat:, fix:, chore:, ...) for the git diff. Output only the message, without markdown.",
		Messages:          []llm.Message{{Role: llm.RoleUser, Content: diff}},
	})
	if err != nil {
		return "", err
	}
	message := strings.TrimSpace(strings.Trim(strings.TrimSpace(resp.Content), "`"))
	if message == "" {
		return "", errors.New("the model returned an empty message")
	}
	return message, nil
}

// GitTurn runs /commit, /push or /pull as a turn, so it shares the permission
// dialog and rendering with the tools the model calls.
func (a *App) GitTurn(ctx context.Context, name, message string) (<-chan assistant.Event, error) {
	args, err := a.gitTurnArgs(ctx, name, message)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}

	return a.ToolTurn(ctx, "git_"+strings.TrimPrefix(name, "/"), name, raw), nil
}

// ToolTurn runs one tool call for a slash command, asking first when the tool
// needs it.
func (a *App) ToolTurn(ctx context.Context, toolName, slash string, raw json.RawMessage) <-chan assistant.Event {
	events := make(chan assistant.Event)
	go func() {
		defer close(events)
		emit := func(event assistant.Event) {
			select {
			case events <- event:
			case <-ctx.Done():
			}
		}
		emit(assistant.Event{Type: assistant.EventToolCall, Tool: toolName, Args: raw})
		if a.needsApproval(toolName, raw) && !AskUser(ctx, a.Confirms, ConfirmRequest{Tool: toolName, Args: raw, Slash: slash}) {
			emit(assistant.Event{Type: assistant.EventToolResult, Tool: toolName, Text: "not approved", Failed: true})
			return
		}
		result, err := a.Tools.Execute(ctx, toolName, raw)
		text := result.Content
		if err != nil {
			result.Error = err.Error()
		}
		if result.Error != "" {
			text = result.Error
		}
		emit(assistant.Event{Type: assistant.EventToolResult, Tool: toolName, Text: text, Failed: result.Error != ""})
	}()
	return events
}

func (a *App) needsApproval(name string, args json.RawMessage) bool {
	t, ok := a.Tools.Get(name)
	return !ok || tool.NeedsConfirmation(t, args)
}

func (a *App) gitTurnArgs(ctx context.Context, name, message string) (map[string]any, error) {
	args := map[string]any{}
	if name != "/commit" {
		return args, nil
	}
	diff, err := git.New(a.RepoRoot).Diff(ctx, true)
	if err != nil {
		return nil, fmt.Errorf("get staged diff: %w", err)
	}
	if strings.TrimSpace(diff) == "" {
		return nil, errors.New("nothing is staged; ask Koala to commit your changes, or run git add first")
	}
	if message == "" {
		message, err = GenerateCommitMessage(ctx, a.Cfg, diff)
		if err != nil {
			return nil, fmt.Errorf("generate commit message: %w", err)
		}
	}
	args["message"] = message
	return args, nil
}

// CommitMessage extracts the message argument from a /commit request.
func CommitMessage(args json.RawMessage) string {
	var in struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(args, &in)
	return in.Message
}
