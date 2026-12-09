package projectscan_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aldzikra/koala/internal/projectscan"
)

func TestProjectTreeSkipsVendoredDirs(t *testing.T) {
	facts, err := projectscan.Scan(context.Background(), &fakeSource{
		files: map[string]string{
			"cmd/server/main.go":     "package main\n",
			"internal/api/routes.go": "package api\n",
			"vendor/lib/lib.go":      "package lib\n",
			"README.md":              "# Demo\n",
		},
		dirs: []string{"cmd", "cmd/server", "internal", "internal/api", "vendor", "vendor/lib"},
		root: "repo",
	})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}

	for _, want := range []string{"cmd/", "internal/", "README.md"} {
		if !strings.Contains(facts.Tree, want) {
			t.Errorf("tree missing %q:\n%s", want, facts.Tree)
		}
	}
	if strings.Contains(facts.Tree, "vendor") {
		t.Errorf("tree must skip vendor:\n%s", facts.Tree)
	}
}
