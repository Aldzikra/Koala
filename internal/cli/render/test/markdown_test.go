package render_test

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/cli/render"
)

func plainMarkdown(t *testing.T, width int) *render.Markdown {
	t.Helper()
	previous := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	t.Cleanup(func() { lipgloss.SetColorProfile(previous) })
	return render.NewMarkdown(width)
}

func TestMarkdownTable(t *testing.T) {
	m := plainMarkdown(t, 80)
	assert.Empty(t, m.Write("| Name | Age |\n| --- | ---: |\n| Ada | 36 |\n| Bob | 7 |\n"))
	assert.Equal(t, strings.Join([]string{
		"  ┌──────┬─────┐",
		"  │ Name │ Age │",
		"  ├──────┼─────┤",
		"  │ Ada  │  36 │",
		"  │ Bob  │   7 │",
		"  └──────┴─────┘",
		"",
	}, "\n"), m.Flush())
}

func TestMarkdownTableAlignment(t *testing.T) {
	m := plainMarkdown(t, 80)
	assert.Empty(t, m.Write("| left | center | right |\n|:---|:---:|---:|\n| l | c | r |\n"))
	assert.Equal(t, strings.Join([]string{
		"  ┌──────┬────────┬───────┐",
		"  │ left │ center │ right │",
		"  ├──────┼────────┼───────┤",
		"  │ l    │   c    │     r │",
		"  └──────┴────────┴───────┘",
		"",
	}, "\n"), m.Flush())
}

func TestMarkdownTableKeepsPipesInCode(t *testing.T) {
	m := plainMarkdown(t, 80)
	assert.Empty(t, m.Write("| A | B |\n| --- | --- |\n| `x|y` | z |\n"))
	output := m.Flush()
	assert.Contains(t, output, "│ x|y │ z │")
	assert.Equal(t, 1, strings.Count(output, "┌"))
}

func TestMarkdownTableKeepsEscapedPipes(t *testing.T) {
	m := plainMarkdown(t, 80)
	assert.Empty(t, m.Write("| A | B |\n| --- | --- |\n| a \\| b | c |\n"))
	output := m.Flush()
	assert.Contains(t, output, "│ a | b │ c │")
	assert.Equal(t, 1, strings.Count(output, "┌"))
}

func TestMarkdownTableWrapsWideCells(t *testing.T) {
	m := plainMarkdown(t, 30)
	assert.Empty(t, m.Write("| Name | Description |\n| --- | --- |\n| x | a long sentence that wraps nicely |\n"))
	output := m.Flush()
	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
	require.Greater(t, len(lines), 5, "the wide cell should wrap over several lines")
	for _, line := range lines {
		assert.LessOrEqual(t, lipgloss.Width(line), 30, "line %q", line)
	}
	assert.True(t, strings.HasPrefix(lines[0], "  ┌"))
	assert.Contains(t, output, "│ x ")
}

func TestMarkdownTableFallsBackToList(t *testing.T) {
	m := plainMarkdown(t, 20)
	assert.Empty(t, m.Write("| Name | Scope | Status |\n| --- | --- | --- |\n| internal | cli | modified |\n"))
	output := m.Flush()
	assert.NotContains(t, output, "┌")
	assert.Contains(t, output, "Name: internal")
	assert.Contains(t, output, "Scope: cli")
	assert.Contains(t, output, "Status: modified")
}

func TestMarkdownTableStreams(t *testing.T) {
	m := plainMarkdown(t, 80)
	assert.Empty(t, m.Write("| A | B |\n| --- | --- |\n"))
	assert.Contains(t, m.Preview(), "rendering table…")
	assert.Empty(t, m.Write("| 1 | 2 |\n"))

	out := m.Write("tail\n")
	assert.Contains(t, out, "┌")
	assert.Contains(t, out, "│ 1 │ 2 │")
	assert.Contains(t, out, "  tail\n")
}

func TestMarkdownInlineAndBlocks(t *testing.T) {
	forceTrueColor(t)

	m := render.NewMarkdown(80)
	output := m.Write("# Title\n**bold** *italic* `code` [link](https://x)\n> quote\n- item\n```diff\n+add\n-rem\n```\n")
	output += m.Flush()

	assert.Contains(t, output, ansiEar, "heading and bullets use the ear accent")
	assert.Contains(t, output, ansiAdd, "diff additions stay green inside a fence")
	assert.Contains(t, output, ansiDel, "diff removals stay red inside a fence")
	assert.Contains(t, output, ansiShade, "quotes and code use shade")
	assert.Contains(t, output, ansiSky, "links use sky")
	assert.Contains(t, output, ansiCodeBg, "inline code has its own background")
	assert.Contains(t, output, "\x1b[1m", "bold survives inline rendering")
	assert.Contains(t, output, "\x1b[3m", "italic renders")
	assert.Contains(t, output, "\x1b[4;", "links are underlined")
	assert.Contains(t, output, ansiRim, "fences and rules use rim")
	assert.NotContains(t, output, "**", "markdown markers are consumed")
	assert.Contains(t, ansi.Strip(output), "https://x", "a different link URL stays visible")
}
