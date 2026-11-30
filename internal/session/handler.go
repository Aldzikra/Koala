package session

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aldzikra/koala/pkg/response"
)

// Handler exposes session endpoints over HTTP.
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler constructs the session HTTP handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	if log == nil {
		log = slog.Default()
	}
	return &Handler{svc: svc, log: log}
}

// Get handles GET /v1/session.
func (h *Handler) Get(c *gin.Context) {
	repoRoot := c.Query("repo_root")
	if repoRoot == "" {
		response.Error(c, response.NewAPIError(
			http.StatusBadRequest,
			response.CodeValidation,
			"repo_root is required",
			map[string]string{"repo_root": "repo_root is required"},
		))
		return
	}

	snapshot, err := h.svc.Snapshot(c.Request.Context(), repoRoot)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.OK(c, toGetResponse(snapshot))
}

// Clear handles POST /v1/session/clear.
func (h *Handler) Clear(c *gin.Context) {
	var req ClearRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ValidationError(c, err)
		return
	}

	if _, err := h.svc.Clear(c.Request.Context(), req.RepoRoot); err != nil {
		h.writeError(c, err)
		return
	}
	response.NoContent(c)
}

func (h *Handler) writeError(c *gin.Context, err error) {
	response.Error(c, toAPIError(err))
}

func toAPIError(err error) *response.APIError {
	var sessionErr *Error
	if !errors.As(err, &sessionErr) {
		return response.NewAPIError(http.StatusInternalServerError, response.CodeInternal, "internal server error", nil)
	}
	switch sessionErr.Kind {
	case KindValidation:
		return response.NewAPIError(http.StatusBadRequest, response.CodeValidation, sessionErr.Message, nil)
	case KindNotFound:
		return response.NewAPIError(http.StatusNotFound, response.CodeNotFound, sessionErr.Message, nil)
	default:
		return response.NewAPIError(http.StatusInternalServerError, response.CodeInternal, "internal server error", nil)
	}
}
