package session

import "github.com/gin-gonic/gin"

// RegisterRoutes registers session endpoints under rg.
func RegisterRoutes(rg *gin.RouterGroup, h *Handler) {
	session := rg.Group("/session")
	session.GET("", h.Get)
	session.POST("/clear", h.Clear)
}
