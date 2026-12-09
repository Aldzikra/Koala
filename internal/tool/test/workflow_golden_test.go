package tool_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkflowGenerateGolden(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
	}{
		{
			name: "go",
			files: map[string]string{
				"go.mod":   "module example.com/hello\n\ngo 1.27.4\n",
				"Makefile": "lint:\n\tgo vet ./...\n\ntest:\n\tgo test ./...\n\nbuild:\n\tgo build ./...\n",
			},
		},
		{
			name: "node",
			files: map[string]string{
				"package.json":      `{"name":"web","engines":{"node":"^20.11.0"},"scripts":{"build":"vite build","lint":"eslint .","test":"vitest run"}}`,
				"package-lock.json": "{}\n",
			},
		},
		{
			name: "rust",
			files: map[string]string{
				"Cargo.toml": "[package]\nname = \"x\"\nedition = \"2021\"\n",
				"Makefile":   "lint:\n\tcargo clippy\n\ntest:\n\tcargo test\n\nbuild:\n\tcargo build\n",
			},
		},
		{
			name: "python",
			files: map[string]string{
				"pyproject.toml":   "[project]\nname = \"x\"\nrequires-python = \">=3.10\"\n",
				"requirements.txt": "pytest\n",
				"Makefile":         "lint:\n\truff check .\n\ntest:\n\tpytest\n",
			},
		},
		{
			name: "mixed",
			files: map[string]string{
				"go.mod":            "module example.com/hello\n\ngo 1.22\n",
				"Makefile":          "lint:\n\tgo vet ./...\n\ntest:\n\tgo test ./...\n",
				"package.json":      `{"name":"web","scripts":{"build":"vite build","lint":"eslint .","test":"vitest run"}}`,
				"package-lock.json": "{}\n",
			},
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			root, svc := setup(t)
			for name, content := range tt.files {
				writeRepoFile(t, root, name, content)
			}
			res := run(t, svc, "workflow_generate", `{"mode":"write"}`)
			require.Empty(t, res.Error)

			got := readWorkflowFile(t, root, ".github/workflows/ci.yml")
			path := filepath.Join("testdata", "workflows", tt.name+".yml")
			if *updateToolGolden {
				require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
				require.NoError(t, os.WriteFile(path, []byte(got), 0o644))
				return
			}
			want, err := os.ReadFile(path)
			if errors.Is(err, os.ErrNotExist) {
				t.Fatalf("missing golden %s; run: go test ./internal/tool/test -run WorkflowGenerateGolden -update", path)
			}
			require.NoError(t, err)
			require.Equal(t, string(want), got)
		})
	}
}
