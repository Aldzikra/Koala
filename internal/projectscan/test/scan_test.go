package projectscan_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aldzikra/koala/internal/projectscan"
)

func TestScanWrapsTreeErrors(t *testing.T) {
	_, err := projectscan.Scan(context.Background(), &fakeSource{filesErr: errBoom})
	if err == nil || !strings.Contains(err.Error(), "read repository tree") {
		t.Fatalf("error = %v, want tree wrap", err)
	}
}

func TestScanRemoteIsOptional(t *testing.T) {
	facts, err := projectscan.Scan(context.Background(), &fakeSource{
		files:  map[string]string{},
		remote: "https://example.com/repo.git",
		root:   "repo",
	})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if facts.Remote != "https://example.com/repo.git" {
		t.Errorf("remote = %q", facts.Remote)
	}

	facts, err = projectscan.Scan(context.Background(), &fakeSource{
		files:     map[string]string{},
		remoteErr: errBoom,
	})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if facts.Remote != "" {
		t.Errorf("remote = %q, want empty on error", facts.Remote)
	}
}

func TestScanEmptyFactsKeepSlices(t *testing.T) {
	facts := scanFiles(t, map[string]string{})

	// Languages, commands, env vars, and the file lists are never reassigned
	// to a detector result, so they stay non-nil empty slices.
	checks := map[string]bool{
		"languages":    facts.Languages == nil,
		"commands":     facts.Commands == nil,
		"env_vars":     facts.EnvVars == nil,
		"config_files": facts.ConfigFiles == nil,
		"ci":           facts.CI == nil,
		"docs":         facts.Docs == nil,
	}
	for name, isNil := range checks {
		if isNil {
			t.Errorf("%s must be initialized to an empty slice", name)
		}
	}
	if facts.Tests.Frameworks == nil || facts.ExistingReadme.Headings == nil ||
		facts.ExistingReadme.KeepBlocks == nil {
		t.Errorf("nested slices must be initialized: %+v", facts)
	}
}

func TestScanConfigDocsCIAndMigrations(t *testing.T) {
	facts := scanFiles(t, map[string]string{
		".github/workflows/ci.yml": "name: ci\n",
		"docs/guide.md":            "# Guide\n",
		"docs/logo.svg":            "<svg/>",
		"config.example.yaml":      "port: 8080\n",
		"Dockerfile":               "FROM scratch\n",
		"migrations/0001_init.sql": "CREATE TABLE t (id int);\n",
	})

	for _, want := range []string{"config.example.yaml", "Dockerfile"} {
		if !contains(facts.ConfigFiles, want) {
			t.Errorf("config files = %+v, missing %q", facts.ConfigFiles, want)
		}
	}
	if !contains(facts.CI, ".github/workflows/ci.yml") {
		t.Errorf("ci = %+v", facts.CI)
	}
	if !contains(facts.Docs, "docs/guide.md") {
		t.Errorf("docs = %+v", facts.Docs)
	}
	if !facts.Migrations {
		t.Error("migrations not detected")
	}
}
