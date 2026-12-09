package projectscan_test

import (
	"testing"

	"github.com/aldzikra/koala/internal/projectscan"
)

func TestTaskRunners(t *testing.T) {
	facts := scanFiles(t, map[string]string{
		"Makefile": "## Build the binary\nbuild:\n\tgo build ./...\n\n## Run tests\ntest:\n\tgo test ./...\n",
		"justfile": "# Format code\nfmt:\n\tgofmt -w .\n",
	})

	for _, want := range []projectscan.Command{
		{Name: "build", Command: "make build", Description: "Build the binary"},
		{Name: "test", Command: "make test", Description: "Run tests"},
		{Name: "fmt", Command: "just fmt", Description: "Format code"},
	} {
		if !contains(facts.Commands, want) {
			t.Errorf("commands = %+v, missing %+v", facts.Commands, want)
		}
	}
}
