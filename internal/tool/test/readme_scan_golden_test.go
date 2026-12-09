package tool_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestReadmeScanGolden pins the full scan payload so extracting the scanner
// into internal/projectscan can be proven byte-identical.
func TestReadmeScanGolden(t *testing.T) {
	_, svc := readmeFixture(t)

	res := run(t, svc, "readme_generate", `{"mode":"scan"}`)
	require.Empty(t, res.Error)

	path := filepath.Join("testdata", "readme_scan.golden")
	if *updateToolGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, []byte(res.Content), 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(want), res.Content, "readme_generate scan output changed")
}
