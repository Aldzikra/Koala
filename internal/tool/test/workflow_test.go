package tool_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/aldzikra/koala/internal/tool"
)

func TestWorkflowGenerateNeedsConfirmation(t *testing.T) {
	_, svc := setup(t)
	wf, ok := svc.Get("workflow_generate")
	require.True(t, ok)
	assert.True(t, wf.RequiresConfirmation())
	assert.False(t, tool.NeedsConfirmation(wf, json.RawMessage(`{"mode":"scan"}`)))
	assert.True(t, tool.NeedsConfirmation(wf, json.RawMessage(`{"mode":"write"}`)))
	assert.True(t, tool.NeedsConfirmation(wf, json.RawMessage(`{}`)))
	assert.True(t, tool.NeedsConfirmation(wf, json.RawMessage(`not json`)))
}

func TestWorkflowGenerateGo(t *testing.T) {
	root, svc := setup(t)
	writeRepoFile(t, root, "go.mod", "module example.com/hello\n\ngo 1.27.4\n")
	writeRepoFile(t, root, "Makefile", "lint:\n\tgo vet ./...\n\ntest:\n\tgo test ./...\n\nbuild:\n\tgo build ./...\n")

	res := run(t, svc, "workflow_generate", `{"mode":"write"}`)
	require.Empty(t, res.Error)
	assert.Contains(t, res.Content, "wrote .github/workflows/ci.yml")
	assert.Contains(t, res.Content, "jobs: lint, test, build")

	content := readWorkflowFile(t, root, ".github/workflows/ci.yml")
	doc := parseWorkflow(t, content)
	assert.Equal(t, []string{"build", "lint", "test"}, workflowJobNames(doc))
	assert.Contains(t, content, "actions/setup-go@v5")
	assert.Contains(t, content, "go-version:")
	assert.Contains(t, content, "cache: true")
	assert.Contains(t, content, "go mod download")
	assert.Contains(t, content, "make lint")
	assert.Contains(t, content, "make test")
	assert.Contains(t, content, "make build")
	assert.Contains(t, content, "permissions:\n  contents: read")
	assert.Contains(t, content, "concurrency:")
	assert.NotContains(t, content, "# TODO")
}

func TestWorkflowGenerateStacks(t *testing.T) {
	tests := []struct {
		name    string
		files   map[string]string
		actions []string
		command []string
	}{
		{
			name: "node",
			files: map[string]string{
				"package.json": `{"name":"web","engines":{"node":"^20.11.0"},"scripts":{"lint":"eslint .","test":"vitest run","build":"vite build"}}`,
			},
			actions: []string{"actions/setup-node@v4"},
			command: []string{"npm run lint", "npm run test", "npm run build", "npm install"},
		},
		{
			name: "rust",
			files: map[string]string{
				"Cargo.toml": "[package]\nname = \"x\"\nedition = \"2021\"\n",
				"Makefile":   "lint:\n\tcargo clippy\n\ntest:\n\tcargo test\n\nbuild:\n\tcargo build\n",
			},
			actions: []string{"dtolnay/rust-toolchain@stable", "Swatinem/rust-cache@v2"},
			command: []string{"cargo fetch", "make lint", "make test", "make build"},
		},
		{
			name: "python",
			files: map[string]string{
				"pyproject.toml": "[project]\nname = \"x\"\nrequires-python = \">=3.10\"\n",
				"Makefile":       "lint:\n\truff check .\n\ntest:\n\tpytest\n",
			},
			actions: []string{"actions/setup-python@v5"},
			command: []string{"pip install -e .", "make lint", "make test"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, svc := setup(t)
			for name, content := range tt.files {
				writeRepoFile(t, root, name, content)
			}
			res := run(t, svc, "workflow_generate", `{"mode":"write"}`)
			require.Empty(t, res.Error)
			content := readWorkflowFile(t, root, ".github/workflows/ci.yml")
			parseWorkflow(t, content)
			for _, action := range tt.actions {
				assert.Contains(t, content, action)
			}
			for _, command := range tt.command {
				assert.Contains(t, content, command)
			}
		})
	}
}

func TestWorkflowGenerateMixedStacks(t *testing.T) {
	root, svc := setup(t)
	writeRepoFile(t, root, "go.mod", "module example.com/hello\n\ngo 1.22\n")
	writeRepoFile(t, root, "Makefile", "lint:\n\tgo vet ./...\n\ntest:\n\tgo test ./...\n")
	writeRepoFile(t, root, "package.json", `{"name":"web","scripts":{"lint":"eslint .","test":"vitest run"}}`)

	res := run(t, svc, "workflow_generate", `{"mode":"write"}`)
	require.Empty(t, res.Error)
	content := readWorkflowFile(t, root, ".github/workflows/ci.yml")
	doc := parseWorkflow(t, content)
	assert.Equal(t, []string{
		"build-go", "build-node", "lint-go", "lint-node", "test-go", "test-node",
	}, workflowJobNames(doc))
	assert.Contains(t, content, "make lint")
	assert.Contains(t, content, "npm run lint")
}

func TestWorkflowGenerateTodoCommands(t *testing.T) {
	root, svc := setup(t)
	writeRepoFile(t, root, "go.mod", "module example.com/hello\n\ngo 1.22\n")

	res := run(t, svc, "workflow_generate", `{"mode":"write"}`)
	require.Empty(t, res.Error)
	content := readWorkflowFile(t, root, ".github/workflows/ci.yml")
	assert.Contains(t, content, "# TODO: add lint command")
	assert.Contains(t, content, "# TODO: add test command")
	assert.Contains(t, content, "# TODO: add build command")
	assert.NotContains(t, content, "# TODO: add install command")
}

func TestWorkflowGenerateOverwrite(t *testing.T) {
	root, svc := setup(t)
	writeRepoFile(t, root, "go.mod", "module example.com/hello\n\ngo 1.22\n")
	writeRepoFile(t, root, "Makefile", "lint:\n\tgo vet ./...\n")
	writeRepoFile(t, root, ".github/workflows/ci.yml", "name: Old\non: push\njobs:\n  old:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo old\n")

	res := run(t, svc, "workflow_generate", `{"mode":"write"}`)
	require.NotEmpty(t, res.Error)
	assert.Contains(t, res.Error, "already exists")
	assert.Contains(t, res.Error, "overwrite: true")
	assert.Contains(t, res.Error, "-name: Old")

	res = run(t, svc, "workflow_generate", `{"mode":"write","overwrite":true}`)
	require.Empty(t, res.Error)
	assert.Contains(t, res.Content, "diff:")
	assert.Contains(t, res.Content, "-name: Old")
	assert.Contains(t, res.Content, "+name: CI")
	assert.Contains(t, readWorkflowFile(t, root, ".github/workflows/ci.yml"), "name: CI")
}

func TestWorkflowGenerateScanAndRelease(t *testing.T) {
	root, svc := setup(t)
	writeRepoFile(t, root, "go.mod", "module example.com/hello\n\ngo 1.22\n")
	writeRepoFile(t, root, "Makefile", "lint:\n\tgo vet ./...\n\ntest:\n\tgo test ./...\n")
	writeRepoFile(t, root, ".github/workflows/pr-checks.yml", "name: PR checks\n")
	writeRepoFile(t, root, ".goreleaser.yaml", "version: 2\n")

	scan := run(t, svc, "workflow_generate", `{"mode":"scan"}`)
	require.Empty(t, scan.Error)
	assert.Contains(t, scan.Content, "existing workflows:")
	assert.Contains(t, scan.Content, ".github/workflows/pr-checks.yml")
	assert.Contains(t, scan.Content, ".github/workflows/ci.yml (create)")
	assert.Contains(t, scan.Content, ".github/workflows/pr-checks.yml (update)")
	assert.Contains(t, scan.Content, ".github/workflows/release.yml (create)")

	res := run(t, svc, "workflow_generate", `{"mode":"write","workflow":"all","overwrite":true}`)
	require.Empty(t, res.Error)
	for _, name := range []string{"ci", "pr-checks", "release"} {
		parseWorkflow(t, readWorkflowFile(t, root, ".github/workflows/"+name+".yml"))
	}
	release := readWorkflowFile(t, root, ".github/workflows/release.yml")
	assert.Contains(t, release, "goreleaser/goreleaser-action@v6")
	assert.Contains(t, release, "contents: write")
	assert.Contains(t, release, "tags: [v*]")
}

func TestWorkflowGenerateMatrixAndErrors(t *testing.T) {
	root, svc := setup(t)
	writeRepoFile(t, root, "go.mod", "module example.com/hello\n\ngo 1.22\n")

	res := run(t, svc, "workflow_generate", `{"mode":"write","matrix_os":["ubuntu-latest","windows-latest"]}`)
	require.Empty(t, res.Error)
	content := readWorkflowFile(t, root, ".github/workflows/ci.yml")
	assert.Contains(t, content, "runs-on: ${{ matrix.os }}")
	assert.Contains(t, content, "- ubuntu-latest")
	assert.Contains(t, content, "- windows-latest")

	res = run(t, svc, "workflow_generate", `{"mode":"write","workflow":"deploy"}`)
	assert.Contains(t, res.Error, "unknown workflow")
	res = run(t, svc, "workflow_generate", `{"mode":"write","workflow":"release"}`)
	assert.Contains(t, res.Error, "release requires")
	res = run(t, svc, "workflow_generate", `{"mode":"write","matrix_os":["bad os"]}`)
	assert.Contains(t, res.Error, "invalid matrix_os")
	res = run(t, svc, "workflow_generate", `{"mode":"bogus"}`)
	assert.Contains(t, res.Error, "unknown mode")
}

func TestWorkflowGenerateUnsupportedProject(t *testing.T) {
	_, svc := setup(t)
	res := run(t, svc, "workflow_generate", `{"mode":"write"}`)
	assert.Contains(t, res.Error, "no supported language")
}

func readWorkflowFile(t *testing.T, root, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	require.NoError(t, err)
	return string(data)
}

func parseWorkflow(t *testing.T, content string) map[string]any {
	t.Helper()
	var doc map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(content), &doc), content)
	require.NotEmpty(t, doc["jobs"])
	return doc
}

func workflowJobNames(doc map[string]any) []string {
	jobs, _ := doc["jobs"].(map[string]any)
	names := make([]string, 0, len(jobs))
	for name := range jobs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
