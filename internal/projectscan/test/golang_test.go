package projectscan_test

import (
	"testing"

	"github.com/aldzikra/koala/internal/projectscan"
)

func TestGoModuleFacts(t *testing.T) {
	facts := scanFiles(t, map[string]string{
		"go.mod": `module example.com/demo

go 1.22

require (
	github.com/gin-gonic/gin v1.9.0
	github.com/spf13/cobra v1.8.0
)
`,
		"main.go": "package main\n",
	})

	if facts.Name != "demo" {
		t.Errorf("name = %q, want demo", facts.Name)
	}
	if !contains(facts.Languages, projectscan.LangVersion{Language: "go", Version: "1.22"}) {
		t.Errorf("languages = %+v, want go 1.22", facts.Languages)
	}
	if !contains(facts.Frameworks, projectscan.Dependency{Name: "gin", Version: "v1.9.0"}) {
		t.Errorf("frameworks = %+v, want gin v1.9.0", facts.Frameworks)
	}
	if !contains(facts.Frameworks, projectscan.Dependency{Name: "cobra", Version: "v1.8.0"}) {
		t.Errorf("frameworks = %+v, want cobra v1.8.0", facts.Frameworks)
	}
	if !contains(facts.Entrypoints, "main.go") {
		t.Errorf("entrypoints = %+v, want main.go", facts.Entrypoints)
	}
}
