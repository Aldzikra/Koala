package tui

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGitHubPrompts(t *testing.T) {
	cases := map[string]struct {
		message string
		want    []string
	}{
		"/pr status": {
			message: githubMessage("/pr", ""),
			want:    []string{"pr_status", "pr_create", "Never merge"},
		},
		"/pr with hint": {
			message: githubMessage("/pr", "reviewer @me"),
			want:    []string{"pr_status", "pr_create", "reviewer @me", "Do not merge"},
		},
		"/checks status": {
			message: githubMessage("/checks", ""),
			want:    []string{"runs_list", "run_view"},
		},
		"/checks branch": {
			message: githubMessage("/checks", "feat/x"),
			want:    []string{"runs_list for feat/x", "run_view"},
		},
		"/ci scan": {
			message: githubMessage("/ci", ""),
			want:    []string{"workflow_generate", "mode=scan", "mode=write", "overwrite"},
		},
		"/ci language": {
			message: githubMessage("/ci", "node"),
			want:    []string{"workflow_generate", "node", "mode=write"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			for _, want := range tc.want {
				assert.Contains(t, tc.message, want)
			}
			assert.False(t, strings.Contains(tc.message, "\n"), "the prompt stays a single paragraph")
		})
	}
}

func TestGitHubPromptDefaults(t *testing.T) {
	assert.Contains(t, githubMessage("/unknown", ""), "workflow_generate")
	assert.Contains(t, githubMessage("/unknown", "rust"), "rust")
}
