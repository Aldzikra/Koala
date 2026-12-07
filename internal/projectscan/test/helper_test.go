package projectscan_test

import (
	"context"
	"errors"
	"sort"
	"testing"

	"github.com/aldzikra/koala/internal/projectscan"
)

// fakeSource is an in-memory projectscan.Source used by detector tests.
type fakeSource struct {
	files     map[string]string
	dirs      []string
	remote    string
	remoteErr error
	filesErr  error
	root      string
}

func (f *fakeSource) ReadFile(_ context.Context, path string) (string, bool, error) {
	content, ok := f.files[path]
	return content, ok, nil
}

func (f *fakeSource) Files(context.Context) ([]string, error) {
	if f.filesErr != nil {
		return nil, f.filesErr
	}
	out := make([]string, 0, len(f.files))
	for name := range f.files {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

func (f *fakeSource) Dirs(context.Context, int) ([]string, error) { return f.dirs, nil }

func (f *fakeSource) RemoteURL(context.Context) (string, error) { return f.remote, f.remoteErr }

func (f *fakeSource) Root() string { return f.root }

func scanFiles(t *testing.T, files map[string]string) projectscan.Facts {
	t.Helper()
	facts, err := projectscan.Scan(context.Background(), &fakeSource{files: files, root: "repo"})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	return facts
}

func contains[T comparable](items []T, want T) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

var errBoom = errors.New("boom")
