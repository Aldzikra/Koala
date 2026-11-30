package assistant

import "github.com/gin-gonic/gin"

// RegisterRoutes registers assistant endpoints under rg.
func RegisterRoutes(rg *gin.RouterGroup, h *Handler) {
	session := rg.Group("/session")
	session.POST("/messages", h.SendMessage)
}
