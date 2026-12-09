package codeinspect_test

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/codeinspect"
)

var update = flag.Bool("update", false, "rewrite golden files")

// fixtureSource serves the checked-in testdata/fixtures tree.
type fixtureSource struct {
	root  string
	files []string
}

func newFixtureSource(t *testing.T) *fixtureSource {
	t.Helper()
	root := filepath.Join("testdata", "fixtures")
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		files = append(files, entry.Name())
	}
	sort.Strings(files)
	return &fixtureSource{root: root, files: files}
}

func (s *fixtureSource) ReadFile(_ context.Context, path string) (string, bool, error) {
	body, err := os.ReadFile(filepath.Join(s.root, filepath.FromSlash(path)))
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return string(body), true, nil
}

func (s *fixtureSource) Files(context.Context) ([]string, error) { return s.files, nil }

func (s *fixtureSource) Dirs(context.Context, int) ([]string, error) { return nil, nil }

func (s *fixtureSource) RemoteURL(context.Context) (string, error) { return "", nil }

func TestInspectGolden(t *testing.T) {
	limits := codeinspect.Limits{File: 50, Function: 10, Complexity: 3, Nesting: 2, Params: 2}
	report, err := codeinspect.Inspect(context.Background(), newFixtureSource(t), codeinspect.Options{Limits: limits})
	require.NoError(t, err)

	got, err := json.MarshalIndent(report, "", "  ")
	require.NoError(t, err)
	got = append(got, '\n')

	golden := filepath.Join("testdata", "report.golden")
	if *update {
		require.NoError(t, os.WriteFile(golden, got, 0o600))
		return
	}
	want, err := os.ReadFile(golden)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got))
}

func TestInspectIsDeterministic(t *testing.T) {
	src := newFixtureSource(t)
	first, err := codeinspect.Inspect(context.Background(), src, codeinspect.Options{})
	require.NoError(t, err)
	second, err := codeinspect.Inspect(context.Background(), src, codeinspect.Options{})
	require.NoError(t, err)
	require.Equal(t, first, second)
}

func TestFindingKindsCovered(t *testing.T) {
	limits := codeinspect.Limits{File: 50, Function: 10, Complexity: 3, Nesting: 2, Params: 2}
	report, err := codeinspect.Inspect(context.Background(), newFixtureSource(t), codeinspect.Options{Limits: limits})
	require.NoError(t, err)

	kinds := map[string]bool{}
	for _, finding := range report.Findings {
		kinds[finding.Kind] = true
		require.NotEmpty(t, finding.Message)
		require.NotEmpty(t, finding.Suggestion)
	}
	for _, kind := range []string{"long_func", "complex_func", "deep_nesting", "many_params", "duplicate", "missing_doc", "todo"} {
		require.True(t, kinds[kind], "missing finding kind %q", kind)
	}
}

func TestDuplicatesPointAtBothCopies(t *testing.T) {
	report, err := codeinspect.Inspect(context.Background(), newFixtureSource(t), codeinspect.Options{})
	require.NoError(t, err)

	var found bool
	for _, dup := range report.Duplicates {
		if dup.Lines < 8 {
			continue
		}
		if (dup.PathA == "a.go" && dup.PathB == "b.go") || (dup.PathA == "b.go" && dup.PathB == "a.go") {
			found = true
			require.Positive(t, dup.LineA)
			require.Positive(t, dup.LineB)
		}
	}
	require.True(t, found, "expected the shared block in a.go and b.go to be reported")
}
