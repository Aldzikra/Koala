package render_test

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
)

func TestFileStatus(t *testing.T) {
	cases := []struct {
		name     string
		index    byte
		work     byte
		letter   string
		staged   bool
		conflict bool
	}{
		{"untracked", '?', '?', "U", false, false},
		{"staged add", 'A', '.', "A", true, false},
		{"staged modify", 'M', '.', "M", true, false},
		{"staged delete", 'D', '.', "D", true, false},
		{"staged rename", 'R', '.', "R", true, false},
		{"staged copy", 'C', '.', "C", true, false},
		{"worktree modify", '.', 'M', "M", false, false},
		{"worktree delete", '.', 'D', "D", false, false},
		{"partially staged", 'M', 'M', "±M", false, false},
		{"added then modified", 'A', 'M', "±M", false, false},
		{"staged then deleted", 'M', 'D', "±D", false, false},
		{"conflict uu", 'U', 'U', "!", false, true},
		{"conflict aa", 'A', 'A', "!", false, true},
		{"conflict dd", 'D', 'D', "!", false, true},
		{"conflict au", 'A', 'U', "!", false, true},
		{"conflict ua", 'U', 'A', "!", false, true},
		{"conflict du", 'D', 'U', "!", false, true},
		{"conflict ud", 'U', 'D', "!", false, true},
		{"ignored", '!', '!', "", false, false},
		{"clean", '.', '.', "", false, false},
		{"empty", 0, 0, "", false, false},
		{"space codes", ' ', 'M', "M", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			letter, staged, conflict := render.FileStatus(tc.index, tc.work)
			assert.Equal(t, tc.letter, letter)
			assert.Equal(t, tc.staged, staged)
			assert.Equal(t, tc.conflict, conflict)
		})
	}
}

func TestFileStatusStyle(t *testing.T) {
	forceTrueColor(t)

	staged := render.FileStatusStyle("M", true, false)
	assert.Contains(t, staged, theme.Styles.DiffMod.Underline(true).Render("M"), "staged letters are underlined")
	conflict := render.FileStatusStyle("!", false, true)
	assert.Contains(t, conflict, theme.Styles.DiffDel.Background(theme.Diff.DelBg).Render("!"))
	assert.Equal(t, "±M", ansi.Strip(render.FileStatusStyle("±M", false, false)))
}
