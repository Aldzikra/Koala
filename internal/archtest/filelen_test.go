package archtest

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// maxFileLines is the hard limit for a non-test Go file. Large files hide
// unrelated concerns and make review harder; split them into focused files
// instead of growing past this bound.
const maxFileLines = 400

// allowlist names the only non-test files allowed to exceed maxFileLines.
// Each entry must explain why the file is a data table rather than logic.
var allowlist = map[string]string{
	"internal/cli/tui/phrases.go":        "status phrase table: one row per mood and language",
	"internal/projectscan/frameworks.go": "framework detection table: one row per framework",
}

func TestNonTestGoFilesStayFocused(t *testing.T) {
	root := moduleRoot(t)

	var offenders []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "bin", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if _, allowed := allowlist[rel]; allowed {
			return nil
		}

		lines, err := lineCount(path)
		if err != nil {
			return err
		}
		if lines > maxFileLines {
			offenders = append(offenders, fmt.Sprintf("%s: %d lines (limit %d)", rel, lines, maxFileLines))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repository: %v", err)
	}

	sort.Strings(offenders)
	for _, offender := range offenders {
		t.Errorf("file exceeds the %d-line limit: %s", maxFileLines, offender)
	}
	if len(offenders) > 0 {
		t.Log("split the file into focused files, or add a justified data-table entry to the allowlist")
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the test directory")
		}
		dir = parent
	}
}

func lineCount(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	lines := bytes.Count(data, []byte("\n"))
	if len(data) > 0 && data[len(data)-1] != '\n' {
		lines++
	}
	return lines, nil
}
