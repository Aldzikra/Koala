package render_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const modulePath = "github.com/aldzikra/koala"

func directImports(t *testing.T, pkg string) []string {
	t.Helper()
	out, err := exec.Command("go", "list", "-f", `{{join .Imports "\n"}}`, pkg).CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.Fields(string(out))
}

// TestRenderImportsStayPure keeps the rendering package free of CLI, session,
// config, and filesystem dependencies.
func TestRenderImportsStayPure(t *testing.T) {
	forbidden := []string{
		modulePath + "/internal/cli",
		modulePath + "/internal/assistant",
		modulePath + "/internal/session",
		modulePath + "/internal/config",
		"os",
		"os/exec",
		"io",
		"io/fs",
		"path/filepath",
	}
	deps := directImports(t, modulePath+"/internal/cli/render")
	for _, dep := range forbidden {
		assert.NotContains(t, deps, dep, "render must not import %s", dep)
	}
}
