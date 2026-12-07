package projectscan_test

import (
	"testing"

	"github.com/aldzikra/koala/internal/projectscan"
)

func TestFrameworksAcrossManifests(t *testing.T) {
	facts := scanFiles(t, map[string]string{
		"package.json": `{"dependencies": {"next": "14.0.0", "react": "^18.2.0"}}`,
		"Cargo.toml":   "[package]\nname = \"demo\"\n\n[dependencies]\naxum = \"0.7\"\n",
	})

	for _, want := range []projectscan.Dependency{
		{Name: "next", Version: "14.0.0"},
		{Name: "react", Version: "18.2.0"},
		{Name: "axum", Version: "0.7"},
	} {
		if !contains(facts.Frameworks, want) {
			t.Errorf("frameworks = %+v, missing %+v", facts.Frameworks, want)
		}
	}
}

func TestUnknownDependenciesAreIgnored(t *testing.T) {
	facts := scanFiles(t, map[string]string{
		"package.json": `{"dependencies": {"left-pad": "1.3.0"}}`,
	})

	if len(facts.Frameworks) != 0 {
		t.Errorf("frameworks = %+v, want none", facts.Frameworks)
	}
}
