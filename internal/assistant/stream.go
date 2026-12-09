package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/session"
	"github.com/aldzikra/koala/pkg/llm"
	"github.com/aldzikra/koala/pkg/utils"
)

// streamState carries the mutable state of a single streaming turn.
type streamState struct {
	svc         *Service
	ctx         context.Context
	sess        session.Session
	userMessage session.Message
	events      chan<- Event

	totalUsage   Usage
	finalContent strings.Builder
	ran          []string
}

// turnOutput is the result of consuming one provider stream.
type turnOutput struct {
	content string
	calls   []llm.ToolCall
	usage   Usage
}

func (s *Service) runStream(
	ctx context.Context,
	sess session.Session,
	userMessage session.Message,
	req llm.ChatRequest,
	events chan<- Event,
) {
	defer close(events)

	st := &streamState{
		svc:         s,
		ctx:         ctx,
		sess:        sess,
		userMessage: userMessage,
		events:      events,
	}
	st.run(req)
}

func (st *streamState) run(req llm.ChatRequest) {
	for iter := 0; ; iter++ {
		turn, done := st.streamTurn(req)
		if done {
			return
		}
		st.totalUsage.add(turn.usage)

		if len(turn.calls) == 0 || st.ctx.Err() != nil {
			break
		}
		if iter >= maxToolIterations {
			st.stopAfterMaxRounds()
			break
		}
		if turn.content != "" {
			st.finalContent.WriteString("\n\n")
		}

		responses := st.svc.runTools(st.ctx, turn.calls, st.events)
		st.recordRuns(turn.calls, responses)
		req.Messages = append(req.Messages,
			llm.Message{Role: llm.RoleAssistant, Content: turn.content, FunctionCalls: turn.calls},
			llm.Message{Role: llm.RoleUser, FunctionResponses: responses},
		)
	}

	if st.ctx.Err() != nil {
		st.abort("stopped by the user")
		return
	}
	st.finish()
}

// streamTurn consumes one provider stream. It reports done=true when the turn
// must stop because the user cancelled or the provider failed; in that case
// the matching error event and partial-turn save have already been handled.
func (st *streamState) streamTurn(req llm.ChatRequest) (turnOutput, bool) {
	chunks, err := st.svc.provider.Stream(st.ctx, req)
	if err != nil {
		st.fail("provider error", providerError(err))
		return turnOutput{}, true
	}

	var out turnOutput
	var content strings.Builder
	for chunk := range chunks {
		if chunk.Err != nil {
			if st.ctx.Err() != nil {
				st.abort("stopped by the user")
			} else {
				st.fail("provider error", providerError(chunk.Err))
			}
			return out, true
		}
		out.usage = usageFromChunk(chunk, out.usage)
		out.calls = append(out.calls, chunk.FunctionCalls...)
		if chunk.Text == "" {
			continue
		}
		content.WriteString(chunk.Text)
		st.finalContent.WriteString(chunk.Text)
		if !st.svc.emit(st.ctx, st.events, Event{Type: EventToken, Text: chunk.Text}) {
			st.abort("stopped by the user")
			return out, true
		}
	}
	out.content = content.String()
	return out, false
}

func usageFromChunk(chunk llm.StreamChunk, current Usage) Usage {
	if chunk.Usage == nil {
		return current
	}
	// Usage is cumulative within one stream.
	return fromLLMUsage(*chunk.Usage)
}

func (st *streamState) fail(reason string, err *Error) {
	st.abort(reason)
	st.svc.emit(st.ctx, st.events, errorEvent(err))
}

func (st *streamState) recordRuns(calls []llm.ToolCall, responses []llm.ToolResult) {
	for i, response := range responses {
		outcome := "ok"
		if response.Response["error"] != nil {
			outcome = "failed"
		}
		args, _ := json.Marshal(calls[i].Args)
		st.ran = append(st.ran, fmt.Sprintf("%s(%s) %s", response.Name, truncateUTF8(string(args), 200), outcome))
	}
}

func (st *streamState) stopAfterMaxRounds() {
	// Keep the turn in history: earlier tools may have changed state.
	notice := fmt.Sprintf("\n\nStopped after %d tool rounds.", maxToolIterations)
	st.finalContent.WriteString(notice)
	st.svc.emit(st.ctx, st.events, Event{Type: EventToken, Text: notice})
}

// abort ends a turn early. When tools already changed something the turn is
// still saved, so the developer can simply say "continue".
func (st *streamState) abort(reason string) {
	if len(st.ran) == 0 {
		return
	}
	note := fmt.Sprintf("[Turn interrupted: %s. Tools already run: %s]", reason, strings.Join(st.ran, ", "))
	content := strings.TrimSpace(st.finalContent.String() + "\n\n" + note)
	message := st.svc.newMessage(st.sess.ID, session.RoleAssistant, content)
	message.InputTokens = st.totalUsage.InputTokens
	message.OutputTokens = st.totalUsage.OutputTokens
	if err := st.svc.sessions.Append(context.WithoutCancel(st.ctx), st.sess.ID, st.userMessage, message); err != nil {
		st.svc.log.Warn("failed to save interrupted turn", "error", err)
	}
}

func (st *streamState) finish() {
	// A turn that only ran tools still belongs in history.
	if len(st.ran) > 0 && strings.TrimSpace(st.finalContent.String()) == "" {
		st.finalContent.WriteString("(no text response)")
	}
	out := ChatOutput{
		MessageID: utils.NewID("msg"),
		Content:   st.finalContent.String(),
		Usage:     st.totalUsage,
	}
	assistantMessage := st.svc.newMessage(st.sess.ID, session.RoleAssistant, out.Content)
	assistantMessage.ID = out.MessageID
	assistantMessage.InputTokens = out.Usage.InputTokens
	assistantMessage.OutputTokens = out.Usage.OutputTokens

	if err := st.svc.sessions.Append(st.ctx, st.sess.ID, st.userMessage, assistantMessage); err != nil {
		st.svc.emit(st.ctx, st.events, errorEvent(sessionFailure(err, "failed to save session history")))
		return
	}
	st.svc.emit(st.ctx, st.events, Event{Type: EventDone, MessageID: out.MessageID, Usage: &out.Usage})
}
