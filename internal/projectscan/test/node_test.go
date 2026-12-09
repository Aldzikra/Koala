package projectscan_test

import (
	"testing"

	"github.com/aldzikra/koala/internal/projectscan"
)

func TestNodeManifestFacts(t *testing.T) {
	facts := scanFiles(t, map[string]string{
		"package.json": `{
  "name": "demo-node",
  "description": "A node demo",
  "engines": {"node": ">=20"},
  "bin": {"demo": "bin/demo.js"},
  "scripts": {"build": "vite build", "start": "node bin/demo.js", "test": "vitest"},
  "dependencies": {"next": "14.0.0", "react": "^18.2.0"}
}`,
	})

	if facts.Name != "demo-node" {
		t.Errorf("name = %q, want demo-node", facts.Name)
	}
	if facts.Description != "A node demo" {
		t.Errorf("description = %q", facts.Description)
	}
	if !contains(facts.Languages, projectscan.LangVersion{Language: "node", Version: ">=20"}) {
		t.Errorf("languages = %+v, want node >=20", facts.Languages)
	}
	if !contains(facts.Frameworks, projectscan.Dependency{Name: "next", Version: "14.0.0"}) {
		t.Errorf("frameworks = %+v, want next", facts.Frameworks)
	}
	if !contains(facts.Frameworks, projectscan.Dependency{Name: "react", Version: "18.2.0"}) {
		t.Errorf("frameworks = %+v, want react without caret", facts.Frameworks)
	}
	if !contains(facts.Commands, projectscan.Command{Name: "build", Command: "npm run build", Description: "vite build"}) {
		t.Errorf("commands = %+v, want npm run build", facts.Commands)
	}
	if !contains(facts.Entrypoints, "bin/demo.js") || !contains(facts.Entrypoints, "npm start") {
		t.Errorf("entrypoints = %+v, want bin script and npm start", facts.Entrypoints)
	}
}
