package middleware

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/gin-gonic/gin"

	"github.com/aldzikra/koala/pkg/response"
)

// Recovery converts panics into a structured 500 response and logs the stack.
func Recovery(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}
			if err, ok := recovered.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				c.Abort()
				return
			}
			log.Error("panic recovered",
				"request_id", response.RequestID(c),
				"panic", fmt.Sprint(recovered),
				"stack", string(debug.Stack()),
			)
			if !c.Writer.Written() {
				response.Error(c, response.NewAPIError(
					http.StatusInternalServerError,
					response.CodeInternal,
					"internal server error",
					nil,
				))
			}
			c.Abort()
		}()
		c.Next()
	}
}
