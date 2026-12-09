package render_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/aldzikra/koala/internal/cli/render"
)

func TestMarkdownStream(t *testing.T) {
	m := render.NewMarkdown(80)
	assert.Empty(t, m.Write("# Ti"))
	assert.Equal(t, "  Title\n  • bold code\n", m.Write("tle\n- **bold** `code`\n"))
	assert.Equal(t, "  ╭── go\n  │ **raw**\n  ╰──\n", m.Write("```go\n**raw**\n```\n"))
	assert.Empty(t, m.Write("tail"))
	assert.Equal(t, "  tail\n", m.Flush())
	assert.Empty(t, m.Flush())
}

func TestSanitize(t *testing.T) {
	assert.Equal(t, "ab\ncd", render.Sanitize("a\x1b[2J\rb\nc\u202ed"))
}

func TestConfirmLinesShowsEveryArgument(t *testing.T) {
	lines := render.ConfirmLines("git_commit", json.RawMessage(`{"message":"feat: x\n\nbody","all":true}`))
	assert.Equal(t, []string{"all: true", "message: feat: x", "", "body"}, lines)
}
