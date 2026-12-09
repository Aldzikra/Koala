package projectscan_test

import (
	"testing"

	"github.com/aldzikra/koala/internal/projectscan"
)

func TestPythonManifestFacts(t *testing.T) {
	facts := scanFiles(t, map[string]string{
		"pyproject.toml": `[project]
name = "demo-py"
description = "A python demo"
requires-python = ">=3.11"

dependencies = [
  "fastapi>=0.100",
  "django==5.0",
]
`,
	})

	if facts.Name != "demo-py" {
		t.Errorf("name = %q, want demo-py", facts.Name)
	}
	if facts.Description != "A python demo" {
		t.Errorf("description = %q", facts.Description)
	}
	if !contains(facts.Languages, projectscan.LangVersion{Language: "python", Version: ">=3.11"}) {
		t.Errorf("languages = %+v, want python >=3.11", facts.Languages)
	}
	if !contains(facts.Frameworks, projectscan.Dependency{Name: "fastapi", Version: "0.100"}) {
		t.Errorf("frameworks = %+v, want fastapi", facts.Frameworks)
	}
	if !contains(facts.Frameworks, projectscan.Dependency{Name: "django", Version: "5.0"}) {
		t.Errorf("frameworks = %+v, want django", facts.Frameworks)
	}
}

func TestPythonRequirementsFacts(t *testing.T) {
	facts := scanFiles(t, map[string]string{
		"requirements.txt":  "# runtime\nexpress==1.0\nfastapi>=0.100\n",
		"tests/test_app.py": "def test_app():\n    pass\n",
	})

	if !contains(facts.Languages, projectscan.LangVersion{Language: "python"}) {
		t.Errorf("languages = %+v, want python", facts.Languages)
	}
	if !contains(facts.Frameworks, projectscan.Dependency{Name: "fastapi", Version: "0.100"}) {
		t.Errorf("frameworks = %+v, want fastapi from requirements", facts.Frameworks)
	}
	if facts.Tests.Files != 1 || !contains(facts.Tests.Frameworks, "pytest") {
		t.Errorf("tests = %+v, want one pytest file", facts.Tests)
	}
}
