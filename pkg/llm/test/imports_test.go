package llm_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const modulePath = "github.com/aldzikra/koala"

// dependencyList asks the Go toolchain for the full, resolved dependency set of
// one package. Using `go list` keeps the test free of new module dependencies.
func dependencyList(t *testing.T, pkg string) []string {
	t.Helper()
	out, err := exec.Command("go", "list", "-deps", pkg).CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.Fields(string(out))
}

// TestProvidersDoNotImportEachOther enforces that every provider is an adapter
// over pkg/llm, never a dependency of another provider.
func TestProvidersDoNotImportEachOther(t *testing.T) {
	forbidden := map[string][]string{
		modulePath + "/pkg/gemini":    {modulePath + "/pkg/openai", modulePath + "/pkg/anthropic"},
		modulePath + "/pkg/openai":    {modulePath + "/pkg/gemini", modulePath + "/pkg/anthropic"},
		modulePath + "/pkg/anthropic": {modulePath + "/pkg/gemini", modulePath + "/pkg/openai"},
	}

	for pkg, banned := range forbidden {
		deps := dependencyList(t, pkg)
		for _, dep := range banned {
			assert.NotContains(t, deps, dep, "%s must not depend on %s", pkg, dep)
		}
	}
}

// TestLLMPackageIsStandardLibraryOnly keeps the contract package free of
// provider SDKs and third-party imports.
func TestLLMPackageIsStandardLibraryOnly(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", `{{join .Imports "\n"}}`, modulePath+"/pkg/llm").CombinedOutput()
	require.NoError(t, err, string(out))

	for _, imported := range strings.Fields(string(out)) {
		first := strings.SplitN(imported, "/", 2)[0]
		assert.NotContains(t, first, ".", "pkg/llm must not import %s", imported)
	}
}
