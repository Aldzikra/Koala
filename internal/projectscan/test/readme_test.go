package projectscan_test

import (
	"strings"
	"testing"

	"github.com/aldzikra/koala/internal/projectscan"
)

const sampleReadme = `# Demo

<p align="center">A small demo project.</p>

<!-- koala:keep -->
Run ` + "`make dev`" + ` after setting API_URL.
<!-- /koala:keep -->

## License

MIT
`

func TestExistingReadmeFacts(t *testing.T) {
	facts := scanFiles(t, map[string]string{"README.md": sampleReadme})

	if !facts.ExistingReadme.Exists {
		t.Fatal("existing README not detected")
	}
	if facts.Description != "A small demo project." {
		t.Errorf("description = %q, want tagline fallback", facts.Description)
	}
	for _, heading := range []string{"Demo", "License"} {
		if !contains(facts.ExistingReadme.Headings, heading) {
			t.Errorf("headings = %+v, missing %q", facts.ExistingReadme.Headings, heading)
		}
	}
	if !contains(facts.ExistingReadme.KeepBlocks, "Run `make dev` after setting API_URL.") {
		t.Errorf("keep blocks = %+v", facts.ExistingReadme.KeepBlocks)
	}
	if facts.Name != "repo" {
		t.Errorf("name = %q, want root fallback", facts.Name)
	}
}

func TestReadmeHelpers(t *testing.T) {
	if got := projectscan.Tagline(sampleReadme); got != "A small demo project." {
		t.Errorf("Tagline = %q", got)
	}
	if got := projectscan.Headings(sampleReadme); !contains(got, "License") {
		t.Errorf("Headings = %+v", got)
	}
	if got := projectscan.KeepBlocks(sampleReadme); len(got) != 1 {
		t.Errorf("KeepBlocks = %+v", got)
	}

	content := "# Demo\n\nFresh content.\n\n## License\n\nMIT\n"
	restored := projectscan.RestoreKeepBlocks(sampleReadme, content)
	if !strings.Contains(restored, "koala:keep") {
		t.Errorf("RestoreKeepBlocks lost the keep block:\n%s", restored)
	}
	if strings.Index(restored, "koala:keep") > strings.Index(restored, "## License") {
		t.Errorf("keep block must be restored before the license section:\n%s", restored)
	}
	if got := projectscan.RestoreKeepBlocks("", content); got != content {
		t.Errorf("RestoreKeepBlocks with no blocks = %q", got)
	}
}
