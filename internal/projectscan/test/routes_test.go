package projectscan_test

import (
	"testing"

	"github.com/aldzikra/koala/internal/projectscan"
)

func TestGinRoutes(t *testing.T) {
	facts := scanFiles(t, map[string]string{
		"internal/api/routes.go": `package api

func Register(r *gin.Engine) {
	v1 := r.Group("/api")
	v1.GET("/health", health)
	v1.POST("/users", createUser)
}
`,
		"internal/api/routes_test.go": `package api

func TestRoutes(t *testing.T) {
	r.GET("/ignored", handler)
}
`,
	})

	for _, want := range []projectscan.Route{
		{Method: "GET", Path: "/api/health"},
		{Method: "POST", Path: "/api/users"},
	} {
		if !contains(facts.Routes, want) {
			t.Errorf("routes = %+v, missing %+v", facts.Routes, want)
		}
	}
	if contains(facts.Routes, projectscan.Route{Method: "GET", Path: "/ignored"}) {
		t.Errorf("routes = %+v, test files must be skipped", facts.Routes)
	}
}
