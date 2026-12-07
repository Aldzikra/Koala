package tool_test

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

var updateDeclarations = flag.Bool("update", false, "update golden files")

// TestDeclarationsGolden pins every tool name, description, and schema. Phase 2
// refactors the registry internals, so this snapshot must stay byte-identical.
func TestDeclarationsGolden(t *testing.T) {
	_, svc := setup(t)

	data, err := json.MarshalIndent(svc.Declarations(), "", "  ")
	require.NoError(t, err)

	path := filepath.Join("testdata", "declarations.golden")
	if *updateDeclarations {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, data, 0o644))
		return
	}
	want, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing golden %s; run: go test ./internal/tool/test -run Declarations -update", path)
	}
	require.NoError(t, err)
	require.Equal(t, string(want), string(data), "tool declarations changed")
}
