package conflict

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Both marker styles of the same stages must reach the same verdict.
func TestBaseRecoveredLikeDiff3(t *testing.T) {
	for name, c := range map[string]struct {
		base, ours, theirs string
		want               string
	}{
		"ours unchanged":   {"a\nb\nc\n", "a\nb\nc\n", "a\nT\nc\n", Theirs},
		"theirs unchanged": {"a\nb\nc\n", "a\nO\nc\n", "a\nb\nc\n", Ours},
		"both changed":     {"a\nb\nc\n", "a\nO\nc\n", "a\nT\nc\n", ""},
		"added by theirs":  {"a\nc\n", "a\nc\n", "a\nT\nc\n", Theirs},
		"at file start":    {"b\nc\n", "b\nc\n", "T\nc\n", Theirs},
		"repeated context": {"k\n{\nb\n}\n{\nz\n}\n", "k\n{\nb\n}\n{\nz\n}\n", "k\n{\nT\n}\n{\nz\n}\n", Theirs},
	} {
		stages := Stages{Base: c.base, Ours: c.ours, Theirs: c.theirs, HasBase: true, HasOurs: true, HasTheirs: true}
		prefix, suffix := "a\n", "c\n"
		ours, base, theirs := "b\n", "b\n", "b\n"
		switch name {
		case "ours unchanged":
			theirs = "T\n"
		case "theirs unchanged":
			ours = "O\n"
		case "both changed":
			ours, theirs = "O\n", "T\n"
		case "added by theirs":
			ours, base, theirs = "", "", "T\n"
		case "at file start":
			prefix, theirs = "", "T\n"
		case "repeated context":
			prefix, suffix, theirs = "k\n{\n", "}\n{\nz\n}\n", "T\n"
		}
		merge := prefix + "<<<<<<< o\n" + ours + "=======\n" + theirs + ">>>>>>> t\n" + suffix
		diff3 := prefix + "<<<<<<< o\n" + ours + "||||||| b\n" + base + "=======\n" + theirs + ">>>>>>> t\n" + suffix
		var got []string
		for _, content := range []string{merge, diff3} {
			fc, err := Parse("f", content, stages)
			require.NoError(t, err, name)
			resolution, _ := AutoResolvable(fc.Blocks[0])
			got = append(got, resolution.Strategy)
		}
		assert.Equal(t, []string{c.want, c.want}, got, name)
	}
}

func TestBaseNotGuessed(t *testing.T) {
	stages := Stages{HasBase: true, HasOurs: true, HasTheirs: true}
	verdict := func(content string, s Stages) bool {
		fc, err := Parse("f", content, s)
		require.NoError(t, err)
		_, ok := AutoResolvable(fc.Blocks[0])
		return ok
	}
	same := "a\n<<<<<<< o\nx\n=======\nx\n>>>>>>> t\nc\n"

	// The context occurs twice, so the place is ambiguous.
	twice := stages
	twice.Base, twice.Ours, twice.Theirs = "a\nb\nc\na\nb\nc\n", "a\nx\nc\na\nx\nc\n", "a\nx\nc\na\nx\nc\n"
	assert.False(t, verdict(same, twice))

	// The context is not in the base at all.
	moved := stages
	moved.Base, moved.Ours, moved.Theirs = "q\nr\n", "a\nx\nc\n", "a\nx\nc\n"
	assert.False(t, verdict(same, moved))

	// The anchors do not enclose this block in the stages.
	other := stages
	other.Base, other.Ours, other.Theirs = "a\nb\nc\n", "a\ny\nc\n", "a\nx\nc\n"
	assert.False(t, verdict(same, other))

	// add/add has no base, even with an empty diff3 base section.
	addAdd := Stages{HasOurs: true, HasTheirs: true, Ours: "x\n", Theirs: "x\n"}
	assert.False(t, verdict("<<<<<<< o\nx\n||||||| b\n=======\nx\n>>>>>>> t\n", addAdd))
}
