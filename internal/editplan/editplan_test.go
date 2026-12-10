package editplan_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/editplan"
)

func TestApplyEdits(t *testing.T) {
	got, err := editplan.ApplyEdits("alpha beta gamma\n", []editplan.Edit{
		{Old: "beta", New: "BETA"},
		{Old: "gamma", New: "gamma delta"},
	})
	require.NoError(t, err)
	require.Equal(t, "alpha BETA gamma delta\n", got)
}

func TestApplyEditsRejectsMissing(t *testing.T) {
	_, err := editplan.ApplyEdits("alpha\n", []editplan.Edit{{Old: "beta", New: "x"}})
	require.ErrorContains(t, err, "not found")
}

func TestApplyEditsRejectsAmbiguous(t *testing.T) {
	_, err := editplan.ApplyEdits("alpha alpha\n", []editplan.Edit{{Old: "alpha", New: "x"}})
	require.ErrorContains(t, err, "occurs 2 times")
}

func TestApplyEditsRejectsEmptyOld(t *testing.T) {
	_, err := editplan.ApplyEdits("alpha\n", []editplan.Edit{{Old: "", New: "x"}})
	require.ErrorContains(t, err, "must not be empty")
}

func TestUnifiedShowsChange(t *testing.T) {
	patch := editplan.Unified("main.go", "a\nb\nc\n", "a\nB\nc\n")
	require.Contains(t, patch, "--- a/main.go")
	require.Contains(t, patch, "+++ b/main.go")
	require.Contains(t, patch, "@@")
	require.Contains(t, patch, "-b")
	require.Contains(t, patch, "+B")
}

func TestUnifiedNoChange(t *testing.T) {
	require.Empty(t, editplan.Unified("x", "same\n", "same\n"))
}

func TestUnifiedNewFile(t *testing.T) {
	patch := editplan.Unified("docs/new.md", "", "hello\n")
	require.Contains(t, patch, "@@ -0,0 +1,1 @@")
	require.Contains(t, patch, "+hello")
}

func TestUnifiedContextLimited(t *testing.T) {
	before := strings.Repeat("line\n", 40)
	after := before + "tail\n"
	patch := editplan.Unified("f.txt", before, after)
	require.LessOrEqual(t, strings.Count(patch, "\n"), 12)
	require.Contains(t, patch, "+tail")
}
