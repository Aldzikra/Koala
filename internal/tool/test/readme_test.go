package tool_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/tool"
)

// readmeFixture builds a small but representative repository so the README
// scanner can exercise every fact category without touching the network.
func readmeFixture(t *testing.T) (string, *tool.Service) {
	t.Helper()
	root, svc := setup(t)

	writeRepoFile(t, root, "go.mod", `module example.com/demo

go 1.27.4

require (
	github.com/gin-gonic/gin v1.10.0
	github.com/spf13/cobra v1.8.1
)
`)
	writeRepoFile(t, root, "Makefile", `## Build the binary
build:
	go build ./...

## Run the tests
test:
	go test ./...
`)
	writeRepoFile(t, root, ".env.example", `# Base URL for the API
API_URL=http://localhost:8080

# Secret token for requests
API_TOKEN=supersecretvalue
`)
	writeRepoFile(t, root, "cmd/server/main.go", "package main\n\nfunc main() {}\n")
	writeRepoFile(t, root, "internal/api/routes.go", `package api

func Register(r *gin.Engine) {
	v1 := r.Group("/api")
	v1.GET("/health", health)
	v1.POST("/users", createUser)
}
`)
	writeRepoFile(t, root, "internal/api/routes_test.go", "package api\n")
	writeRepoFile(t, root, "migrations/0001_init.sql", "CREATE TABLE users (id int);\n")
	writeRepoFile(t, root, "docs/guide.md", "# Guide\n")
	writeRepoFile(t, root, ".github/workflows/ci.yml", "name: ci\n")
	writeRepoFile(t, root, "Dockerfile", "FROM scratch\n")
	writeRepoFile(t, root, "config.example.yaml", "port: 8080\n")
	writeRepoFile(t, root, "assets/logo/dark.svg", "<svg></svg>\n")
	writeRepoFile(t, root, "assets/logo/light.svg", "<svg></svg>\n")
	writeRepoFile(t, root, "assets/demo.gif", "gif\n")
	writeRepoFile(t, root, "LICENSE", `MIT License

Copyright (c) 2024 Koala Team

Permission is hereby granted, free of charge, to any person obtaining a copy.
`)
	writeRepoFile(t, root, "README.md", `# Demo

<p align="center">A small demo project.</p>

<!-- koala:keep -->
Run `+"`make dev`"+` after setting API_URL.
<!-- /koala:keep -->

## License

MIT
`)
	return root, svc
}

func jsonArgs(t *testing.T, value map[string]any) string {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	return string(data)
}

func TestReadmeNeedsConfirmation(t *testing.T) {
	_, svc := setup(t)
	readme, ok := svc.Get("readme_generate")
	require.True(t, ok)
	assert.True(t, readme.RequiresConfirmation())

	for raw, want := range map[string]bool{
		`{"mode":"scan"}`:                      false,
		`{"mode":"scan","template":"default"}`: false,
		`{"mode":"write","content":"# Demo"}`:  true,
		`{"mode":"write"}`:                     true,
		`{"mode":""}`:                          true,
		`not json`:                             true,
		`[]`:                                   true,
	} {
		assert.Equal(t, want, tool.NeedsConfirmation(readme, json.RawMessage(raw)), raw)
	}
}

func TestReadmeScanCollectsProjectFacts(t *testing.T) {
	_, svc := readmeFixture(t)

	res := run(t, svc, "readme_generate", `{"mode":"scan"}`)
	require.Empty(t, res.Error)

	const marker = "\n\nWrite the README using this template:\n\n"
	idx := strings.Index(res.Content, marker)
	require.GreaterOrEqual(t, idx, 0, "scan output must separate facts from the template")

	var facts tool.ProjectFacts
	require.NoError(t, json.Unmarshal([]byte(res.Content[:idx]), &facts))

	assert.Equal(t, "demo", facts.Name)
	assert.Equal(t, "A small demo project.", facts.Description)
	assert.Contains(t, facts.Languages, tool.LangVersion{Language: "go", Version: "1.27.4"})
	assert.Contains(t, facts.Frameworks, tool.Dependency{Name: "gin", Version: "v1.10.0"})
	assert.Contains(t, facts.Frameworks, tool.Dependency{Name: "cobra", Version: "v1.8.1"})
	assert.Contains(t, facts.Entrypoints, "cmd/server/main.go")

	assert.Contains(t, facts.Commands, tool.Command{Name: "build", Command: "make build", Description: "Build the binary"})
	assert.Contains(t, facts.Commands, tool.Command{Name: "test", Command: "make test", Description: "Run the tests"})

	assert.Contains(t, facts.EnvVars, tool.EnvVar{Name: "API_URL", Example: "http://localhost:8080", Description: "Base URL for the API"})
	assert.Contains(t, facts.EnvVars, tool.EnvVar{Name: "API_TOKEN", Example: "[REDACTED]", Description: "Secret token for requests"})

	assert.Contains(t, facts.Routes, tool.Route{Method: "GET", Path: "/api/health"})
	assert.Contains(t, facts.Routes, tool.Route{Method: "POST", Path: "/api/users"})

	assert.True(t, facts.Migrations)
	assert.Equal(t, tool.TestInfo{Files: 1, Frameworks: []string{"go test"}}, facts.Tests)
	assert.Contains(t, facts.ConfigFiles, "config.example.yaml")
	assert.Contains(t, facts.ConfigFiles, ".env.example")
	assert.Contains(t, facts.CI, ".github/workflows/ci.yml")
	assert.Contains(t, facts.Docs, "docs/guide.md")

	assert.Equal(t, tool.AssetInfo{LogoLight: "assets/logo/light.svg", LogoDark: "assets/logo/dark.svg", Demo: "assets/demo.gif"}, facts.Assets)
	assert.Equal(t, tool.LicenseInfo{SPDX: "MIT", Year: "2024", Owner: "Koala Team"}, facts.License)

	assert.True(t, facts.ExistingReadme.Exists)
	assert.Contains(t, facts.ExistingReadme.Headings, "Demo")
	assert.Contains(t, facts.ExistingReadme.Headings, "License")
	assert.Contains(t, facts.ExistingReadme.KeepBlocks, "Run `make dev` after setting API_URL.")

	assert.Contains(t, facts.Tree, "cmd/")
	assert.Contains(t, facts.Tree, "internal/")
	assert.Contains(t, facts.Tree, "README.md")

	template := res.Content[idx+len(marker):]
	assert.Contains(t, template, "## Features")
	assert.Contains(t, template, "## License")
}

func TestReadmeWriteValidatesInput(t *testing.T) {
	_, svc := readmeFixture(t)

	for _, tc := range []struct {
		name string
		args string
		want string
	}{
		{"missing content", `{"mode":"write"}`, "content is required"},
		{"unsafe prefix", `{"mode":"write","content":"plain text"}`, "content must start with"},
		{"wrong extension", `{"mode":"write","content":"# Demo","output_path":"README.txt"}`, "output_path must end with .md"},
		{"outside repo", `{"mode":"write","content":"# Demo","output_path":"../escape.md"}`, "path"},
		{"bad template", `{"mode":"scan","template":"../evil"}`, "invalid template name"},
		{"missing template", `{"mode":"scan","template":"does-not-exist"}`, "not found"},
		{"missing mode", `{}`, "mode is required"},
		{"unknown mode", `{"mode":"bogus"}`, "unknown mode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, svc, "readme_generate", tc.args)
			assert.Contains(t, res.Error, tc.want)
		})
	}
}

func TestReadmeWritePreservesKeepBlocks(t *testing.T) {
	root, svc := readmeFixture(t)
	newContent := "# Demo\n\nFresh content.\n\n## License\n\nMIT\n"

	res := run(t, svc, "readme_generate", jsonArgs(t, map[string]any{
		"mode":    "write",
		"content": newContent,
	}))
	require.Empty(t, res.Error)
	assert.Contains(t, res.Content, "wrote README.md")
	assert.Contains(t, res.Content, "headings:")
	assert.Contains(t, res.Content, "Demo")

	written, err := os.ReadFile(filepath.Join(root, "README.md"))
	require.NoError(t, err)
	assert.Contains(t, string(written), "Run `make dev` after setting API_URL.")
	assert.Contains(t, string(written), "## License")
	assert.Contains(t, string(written), "Fresh content.")

	// Opting out drops the preserved block and writes exactly the new content.
	res = run(t, svc, "readme_generate", jsonArgs(t, map[string]any{
		"mode":            "write",
		"content":         newContent,
		"preserve_custom": false,
	}))
	require.Empty(t, res.Error)

	written, err = os.ReadFile(filepath.Join(root, "README.md"))
	require.NoError(t, err)
	assert.Equal(t, newContent, string(written))
	assert.NotContains(t, string(written), "koala:keep")
}

func TestReadmeWriteCreatesNestedFileAndAcceptsH1(t *testing.T) {
	root, svc := readmeFixture(t)

	res := run(t, svc, "readme_generate", jsonArgs(t, map[string]any{
		"mode":        "write",
		"content":     "<h1 align=\"center\">Demo</h1>\n",
		"output_path": "docs/README.md",
	}))
	require.Empty(t, res.Error)
	assert.Contains(t, res.Content, "created: true")

	content, err := os.ReadFile(filepath.Join(root, "docs", "README.md"))
	require.NoError(t, err)
	assert.Equal(t, "<h1 align=\"center\">Demo</h1>\n", string(content))
}
