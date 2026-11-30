package middleware

import (
	"context"
	"regexp"

	"github.com/gin-gonic/gin"

	"github.com/aldzikra/koala/pkg/response"
	"github.com/aldzikra/koala/pkg/utils"
)

type requestIDContextKey struct{}

var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

// RequestID ensures every request has a request ID. A well-formed caller
// header is reused; otherwise a new ID is generated.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader("X-Request-ID")
		if !requestIDPattern.MatchString(id) {
			id = utils.NewID("req")
		}
		c.Set(response.RequestIDKey, id)
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), requestIDContextKey{}, id))
		c.Header("X-Request-ID", id)
		c.Next()
	}
}

// RequestIDFromContext returns the request ID stored in ctx by RequestID.
func RequestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDContextKey{}).(string)
	return id
}
