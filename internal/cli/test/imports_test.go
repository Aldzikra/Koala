package cli_test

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

func internalImports(deps []string) []string {
	var out []string
	for _, dep := range deps {
		if strings.HasPrefix(dep, modulePath+"/internal/") || dep == modulePath+"/internal" {
			out = append(out, dep)
		}
	}
	return out
}

// TestThemeHasNoInternalDependencies keeps the palette a leaf package.
func TestThemeHasNoInternalDependencies(t *testing.T) {
	assert.Empty(t, internalImports(directImports(t, modulePath+"/internal/cli/theme")))
}

// TestRenderOnlyDependsOnThemeAndLLM keeps rendering free of the CLI, app,
// config, session, and filesystem layers.
func TestRenderOnlyDependsOnThemeAndLLM(t *testing.T) {
	allowed := map[string]bool{
		modulePath + "/internal/cli/theme": true,
		modulePath + "/pkg/llm":            true,
	}
	for _, dep := range internalImports(directImports(t, modulePath+"/internal/cli/render")) {
		assert.True(t, allowed[dep], "render must not import %s", dep)
	}
}

// TestAppStaysBelowTheUI keeps application wiring independent from every
// interactive package.
func TestAppStaysBelowTheUI(t *testing.T) {
	forbiddenExact := []string{
		modulePath + "/internal/cli",
		modulePath + "/internal/cli/tui",
	}
	forbiddenPrefix := []string{
		"github.com/spf13/cobra",
		"github.com/charmbracelet/bubbletea",
		"github.com/charmbracelet/bubbles",
	}
	for _, dep := range directImports(t, modulePath+"/internal/cli/app") {
		for _, bad := range forbiddenExact {
			assert.NotEqual(t, bad, dep, "app must not import %s", bad)
		}
		for _, bad := range forbiddenPrefix {
			assert.False(t, strings.HasPrefix(dep, bad), "app must not import %s", dep)
		}
	}
}

// TestTUIIsNotTheCommandLayer keeps the terminal UI from depending on cobra or
// the command package itself.
func TestTUIIsNotTheCommandLayer(t *testing.T) {
	for _, dep := range directImports(t, modulePath+"/internal/cli/tui") {
		assert.NotEqual(t, modulePath+"/internal/cli", dep, "tui must not import the command package")
		assert.False(t, strings.HasPrefix(dep, "github.com/spf13/cobra"),
			"tui must not import cobra")
	}
}
