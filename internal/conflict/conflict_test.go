package conflict

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var all = Stages{HasBase: true, HasOurs: true, HasTheirs: true}

const standard = "a\n<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> side\nb\n<<<<<<< HEAD\n=======\nnew\n>>>>>>> side\n"

func TestParseMarkers(t *testing.T) {
	fc, err := Parse("a.go", standard, all)
	require.NoError(t, err)
	require.Len(t, fc.Blocks, 2)
	assert.Equal(t, "go", fc.Language)
	assert.Equal(t, []string{"ours"}, fc.Blocks[0].Ours)
	assert.Equal(t, []string{"theirs"}, fc.Blocks[0].Theirs)
	assert.False(t, fc.Blocks[0].HasBase)
	assert.Equal(t, []string{"a"}, fc.Blocks[0].Context[0])
	assert.Empty(t, fc.Blocks[1].Ours)
	assert.Equal(t, 8, fc.Blocks[1].StartLine)

	diff3, err := Parse("x", "<<<<<<< a\no\n||||||| base\nb\n=======\nt\n>>>>>>> c\n", all)
	require.NoError(t, err)
	assert.Equal(t, []string{"b"}, diff3.Blocks[0].Base)
	assert.True(t, diff3.Blocks[0].HasBase)

	crlf, err := Parse("x", "<<<<<<< a\r\no\r\n=======\r\nt\r\n>>>>>>> c\r\nz\r\n", all)
	require.NoError(t, err)
	assert.Equal(t, []string{"o"}, crlf.Blocks[0].Ours)

	quoted := "s := \"<<<<<<< not\"\n// >>>>>>> not\n<<<<<<<< eight\nTitle\n=======\n"
	none, err := Parse("x", quoted, all)
	require.NoError(t, err)
	assert.Empty(t, none.Blocks)
	assert.False(t, HasMarkers(quoted))

	for _, broken := range []string{
		"<<<<<<< a\no\n", "<<<<<<< a\n<<<<<<< b\n=======\n>>>>>>> c\n",
		"<<<<<<< a\n>>>>>>> c\n", "<<<<<<< a\n=======\n=======\n>>>>>>> c\n",
	} {
		_, err := Parse("x", broken, all)
		assert.Error(t, err, broken)
	}
}

func TestKinds(t *testing.T) {
	for want, stages := range map[string]Stages{
		KindContent: all, KindAddAdd: {HasOurs: true, HasTheirs: true},
		KindDeleteModify: {HasBase: true, HasTheirs: true}, KindRename: {HasOurs: true},
		KindBinary: {HasOurs: true, HasTheirs: true, Ours: "a\x00b"},
	} {
		fc, err := Parse("x", "", stages)
		require.NoError(t, err)
		assert.Equal(t, want, fc.Kind)
	}
}

func TestAutoResolvableOnlyWhenCertain(t *testing.T) {
	for name, c := range map[string]struct {
		block Block
		want  string
	}{
		"same":       {Block{Ours: []string{"x"}, Theirs: []string{"x"}, HasBase: true}, Ours},
		"ours kept":  {Block{Ours: []string{"b"}, Base: []string{"b"}, Theirs: []string{"t"}, HasBase: true}, Theirs},
		"theirs old": {Block{Ours: []string{"o"}, Base: []string{"b"}, Theirs: []string{"b"}, HasBase: true}, Ours},
		"whitespace": {Block{Ours: []string{"x"}, Theirs: []string{"x  "}, HasBase: true}, Ours},
		"different":  {Block{Ours: []string{"o"}, Base: []string{"b"}, Theirs: []string{"t"}, HasBase: true}, ""},
		"indent":     {Block{Ours: []string{"x"}, Theirs: []string{"  x"}, HasBase: true}, ""},
		"no base":    {Block{Ours: []string{"x"}, Theirs: []string{"x"}}, ""},
	} {
		got, ok := AutoResolvable(c.block)
		assert.Equal(t, c.want != "", ok, name)
		assert.Equal(t, c.want, got.Strategy, name)
	}
}

func TestApply(t *testing.T) {
	fc, err := Parse("x", standard, all)
	require.NoError(t, err)
	first := Resolution{BlockIndex: 0, Strategy: BothTheirFirst}
	second := Resolution{BlockIndex: 1, Strategy: Custom, Lines: []string{"mine"}}
	out, err := Apply(fc, standard, []Resolution{second, first})
	require.NoError(t, err)
	assert.Equal(t, "a\ntheirs\nours\nb\nmine\n", out)

	partial, err := ApplyPartial(fc, standard, []Resolution{second})
	require.NoError(t, err)
	assert.True(t, HasMarkers(partial))

	for _, bad := range [][]Resolution{
		{first}, {first, second, second}, {first, first},
		{first, {BlockIndex: 1, Strategy: "x"}},
		{first, {BlockIndex: 1, Strategy: Custom, Lines: []string{"======="}}},
		{first, {BlockIndex: 7, Strategy: Ours}},
	} {
		_, err := Apply(fc, standard, bad)
		assert.Error(t, err, bad)
	}
	_, err = Apply(fc, strings.Replace(standard, "<<<<<<< HEAD", "edited", 1), []Resolution{first, second})
	assert.ErrorContains(t, err, "changed")

	crlf := "<<<<<<< a\r\no\r\n=======\r\nt\r\n>>>>>>> c\r\nz\r\n"
	fc, err = Parse("x", crlf, all)
	require.NoError(t, err)
	out, err = Apply(fc, crlf, []Resolution{{Strategy: Custom, Lines: []string{"n"}}})
	require.NoError(t, err)
	assert.Equal(t, "n\r\nz\r\n", out)
}
