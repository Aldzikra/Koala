package projectscan_test

import (
	"testing"

	"github.com/aldzikra/koala/internal/projectscan"
)

func TestEnvExampleFacts(t *testing.T) {
	facts := scanFiles(t, map[string]string{
		".env.example": `# Base URL for the API
API_URL=http://localhost:8080

# Secret token for requests
API_TOKEN=supersecretvalue

export REGION="eu-west-1"
`,
	})

	for _, want := range []projectscan.EnvVar{
		{Name: "API_URL", Example: "http://localhost:8080", Description: "Base URL for the API"},
		{Name: "API_TOKEN", Example: "[REDACTED]", Description: "Secret token for requests"},
		{Name: "REGION", Example: "eu-west-1"},
	} {
		if !contains(facts.EnvVars, want) {
			t.Errorf("env vars = %+v, missing %+v", facts.EnvVars, want)
		}
	}
}
