package theme_test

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

// TestThemeImportsOnlyLipgloss enforces that the theme package stays a pure
// palette and style library.
func TestThemeImportsOnlyLipgloss(t *testing.T) {
	assert.Equal(t, []string{"github.com/charmbracelet/lipgloss"},
		directImports(t, modulePath+"/internal/cli/theme"))
}
