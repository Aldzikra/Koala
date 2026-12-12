package gh

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateArgsAllowlist(t *testing.T) {
	for _, args := range [][]string{
		{"pr", "close", "1"},
		{"api", "--method", "POST", "repos/acme/demo/pulls/1/comments"},
		{"api", "--method", "GET", "repos/acme/demo/issues/1"},
		{"api", "repos/acme/demo/pulls/1/comments", "--input", "x"},
		{"run", "watch", "1"},
		{"run", "watch", "1", "--exit-status"},
		{"pr", "merge", "1", "--admin"},
		{"auth", "token"},
		{"pr", "create", "--title", "x", "--unknown", "x"},
	} {
		err := validateArgs(args)
		if args[0] == "run" && len(args) == 4 && args[3] == "--exit-status" {
			assert.NoError(t, err, strings.Join(args, " "))
			continue
		}
		assert.ErrorIs(t, err, ErrForbidden, strings.Join(args, " "))
	}

	assert.NoError(t, validateArgs([]string{"pr", "view", "42", "--json", "number"}))
	assert.NoError(t, validateArgs([]string{"pr", "create", "--title", "x", "--repo", "acme/demo", "--body-file", "x"}))
	assert.NoError(t, validateArgs([]string{"api", "--method", "GET", "repos/acme/demo/pulls/1/comments"}))
	assert.NoError(t, validateArgs([]string{"api", "repos/acme/demo/issues/1/comments"}))
}

func TestValidateAPIWritesOnlyReviews(t *testing.T) {
	assert.NoError(t, validateArgs([]string{"api", "--method", "GET", "--paginate", "repos/a/b/pulls/1/files"}))
	assert.NoError(t, validateArgs([]string{"api", "--method", "POST", "repos/a/b/pulls/1/reviews", "--input", "-"}))
	for _, args := range [][]string{
		{"api", "--method", "POST", "repos/a/b/pulls/1/reviews"},
		{"api", "--method", "POST", "repos/a/b/pulls/1/reviews", "--input", "secrets.json"},
		{"api", "--method", "POST", "repos/a/b/pulls/1/merge", "--input", "-"},
		{"api", "--method", "POST", "repos/a/b/issues/1/comments", "--input", "-"},
		{"api", "--method", "PUT", "repos/a/b/pulls/1/reviews", "--input", "-"},
		{"api", "--method", "DELETE", "repos/a/b/pulls/1/reviews"},
		{"api", "--method", "POST", "repos/a/b/pulls/1/reviews", "-f", "event=APPROVE"},
		{"api", "--method", "GET", "repos/a/b/pulls/1/files", "--input", "-"},
	} {
		assert.ErrorIs(t, validateArgs(args), ErrForbidden, strings.Join(args, " "))
	}
}
