package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aldzikra/koala/pkg/response"
)

// Handler exposes assistant endpoints over HTTP.
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler constructs the assistant HTTP handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	if log == nil {
		log = slog.Default()
	}
	return &Handler{svc: svc, log: log}
}

// SendMessage handles POST /v1/session/messages.
func (h *Handler) SendMessage(c *gin.Context) {
	var req SendMessageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ValidationError(c, err)
		return
	}

	if req.Stream {
		h.stream(c, req)
		return
	}

	out, err := h.svc.Chat(c.Request.Context(), req.toInput())
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.OK(c, toResponse(out))
}

func (h *Handler) stream(c *gin.Context, req SendMessageRequest) {
	events, err := h.svc.Stream(c.Request.Context(), req.toInput())
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	c.Writer.Flush()

	for event := range events {
		switch event.Type {
		case EventToken:
			if err := writeSSE(c, "token", TokenEvent{Text: event.Text}); err != nil {
				h.log.Debug("sse write failed", "request_id", response.RequestID(c), "error", err)
				return
			}
		case EventToolCall:
			if err := writeSSE(c, "tool_call", ToolCallEvent{ID: event.ToolID, Name: event.Tool, Args: event.Args}); err != nil {
				h.log.Debug("sse write failed", "request_id", response.RequestID(c), "error", err)
				return
			}
		case EventToolResult:
			status := "success"
			if event.Failed {
				status = "error"
			}
			if err := writeSSE(c, "tool_result", ToolResultEvent{
				ID: event.ToolID, Name: event.Tool, Status: status, Truncated: event.Truncated,
			}); err != nil {
				h.log.Debug("sse write failed", "request_id", response.RequestID(c), "error", err)
				return
			}
		case EventDone:
			usage := Usage{}
			if event.Usage != nil {
				usage = *event.Usage
			}
			if err := writeSSE(c, "done", DoneEvent{
				MessageID: event.MessageID,
				Usage:     toUsageDTO(usage),
			}); err != nil {
				h.log.Debug("sse write failed", "request_id", response.RequestID(c), "error", err)
				return
			}
		case EventError:
			payload := ErrorEvent{Code: string(response.CodeInternal), Message: "internal server error"}
			if event.Err != nil {
				payload = ErrorEvent{Code: string(event.Err.Kind), Message: publicMessage(event.Err)}
			}
			if err := writeSSE(c, "error", payload); err != nil {
				h.log.Debug("sse write failed", "request_id", response.RequestID(c), "error", err)
			}
			return
		}
	}
}

func (h *Handler) writeError(c *gin.Context, err error) {
	response.Error(c, toAPIError(err))
}

func writeSSE(c *gin.Context, event string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode SSE payload: %w", err)
	}
	if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, data); err != nil {
		return fmt.Errorf("write SSE event: %w", err)
	}
	c.Writer.Flush()
	return nil
}

func toAPIError(err error) *response.APIError {
	var svcErr *Error
	if !errors.As(err, &svcErr) {
		return response.NewAPIError(http.StatusInternalServerError, response.CodeInternal, "internal server error", nil)
	}

	switch svcErr.Kind {
	case KindValidation:
		return response.NewAPIError(http.StatusBadRequest, response.CodeValidation, svcErr.Message, nil)
	case KindRateLimited:
		return response.NewAPIError(http.StatusTooManyRequests, response.CodeRateLimited, svcErr.Message, nil)
	case KindProvider:
		return response.NewAPIError(http.StatusBadGateway, response.CodeProvider, svcErr.Message, nil)
	case KindTimeout:
		return response.NewAPIError(http.StatusGatewayTimeout, response.CodeTimeout, svcErr.Message, nil)
	default:
		return response.NewAPIError(http.StatusInternalServerError, response.CodeInternal, "internal server error", nil)
	}
}

func publicMessage(err *Error) string {
	if err.Kind == KindInternal {
		return "internal server error"
	}
	return err.Message
}
