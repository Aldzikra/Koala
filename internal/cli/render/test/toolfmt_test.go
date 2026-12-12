package render_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/cli/render"
)

var (
	ansiSprout   string
	ansiEmber    string
	ansiHoney    string
	ansiBark     string
	ansiSky      string
	ansiLavender string
	ansiAdd      string
	ansiDel      string
	ansiMod      string
	ansiHunk     string
	ansiGit      string
	ansiTMeta    string
	ansiTDim     string
	ansiTBark    string
	ansiTSky     string
	ansiTLav     string
	ansiTOk      string
	ansiTWarn    string
	ansiTErr     string
	ansiEar      string
	ansiFur      string
	ansiShade    string
	ansiText     string
	ansiRim      string
	ansiGrepBg   string
	ansiCodeBg   string
)

func forceTrueColor(t *testing.T) {
	t.Helper()
	previous := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(previous) })
	ansiSprout = foregroundCode("#8FCB7A")
	ansiEmber = foregroundCode("#E7766B")
	ansiHoney = foregroundCode("#E3B75A")
	ansiBark = foregroundCode("#C9A27E")
	ansiSky = foregroundCode("#7FB3E0")
	ansiLavender = foregroundCode("#B49BE0")
	ansiAdd = foregroundCode("#56D364")
	ansiDel = foregroundCode("#FF7B72")
	ansiMod = foregroundCode("#F2CC60")
	ansiHunk = foregroundCode("#79C0FF")
	ansiGit = foregroundCode("#FF8A3D")
	ansiTMeta = foregroundCode("#C8D1DB")
	ansiTDim = foregroundCode("#B0BAC5")
	ansiTBark = foregroundCode("#FFB86B")
	ansiTSky = foregroundCode("#4FC3FF")
	ansiTLav = foregroundCode("#C792EA")
	ansiTOk = foregroundCode("#56D364")
	ansiTWarn = foregroundCode("#F2CC60")
	ansiTErr = foregroundCode("#FF7B72")
	ansiEar = foregroundCode("#E8A0A8")
	ansiFur = foregroundCode("#9AA5B1")
	ansiShade = foregroundCode("#7C8794")
	ansiText = foregroundCode("#E6E8EB")
	ansiRim = foregroundCode("#4A515B")
	ansiGrepBg = backgroundCode("#3A3320")
	ansiCodeBg = backgroundCode("#24272D")
}

func foregroundCode(hex string) string {
	return escapeCode(lipgloss.NewStyle().Foreground(lipgloss.Color(hex)).Render("x"))
}

func backgroundCode(hex string) string {
	return escapeCode(lipgloss.NewStyle().Background(lipgloss.Color(hex)).Render("x"))
}

func escapeCode(rendered string) string {
	end := strings.IndexByte(rendered, 'm')
	if end < 0 {
		return ""
	}
	return strings.TrimPrefix(rendered[:end], "\x1b[")
}

type toolFormatCase struct {
	name   string
	tool   string
	args   string
	input  string
	plain  string
	checks [][]string
}

func TestFormatToolOutput(t *testing.T) {
	forceTrueColor(t)

	cases := []toolFormatCase{
		{
			name:  "porcelain status",
			tool:  "git_status",
			input: " M internal/cli/tui.go\nMM cmd/main.go\nUU merge.go\nR  old.go -> new.go\n?? new.txt\nworking tree clean",
			plain: "M internal/cli/tui.go\n±M cmd/main.go\n! merge.go\nR old.go -> new.go\nU new.txt\nworking tree clean",
			checks: [][]string{
				{ansiMod},
				{ansiTDim, ansiMod},
				{ansiDel},
				{ansiTSky, ansiTDim, ansiText, ansiTMeta},
				{ansiTOk},
				{ansiAdd},
			},
		},
		{
			name:  "diff",
			tool:  "git_diff",
			input: "diff --git a/x b/x\nindex 33cfac2..67abf84 100644\n--- a/x\n+++ b/x\n#0 @@ -387,7 +387,7 @@ func main() {\n@@ -1,2 +1,2 @@\n-old\n+new\n context\n\\ No newline at end of file",
			checks: [][]string{
				{ansiText},
				{ansiText},
				{ansiText},
				{ansiText},
				{ansiGit, ansiHunk},
				{ansiHunk},
				{ansiDel},
				{ansiAdd},
				{ansiTDim},
				{ansiTDim},
			},
		},
		{
			name:  "analyze diff",
			tool:  "git_ops",
			args:  `{"action":"analyze_diff"}`,
			input: "M  +42 -9  internal/cli/tui.go  [code] [RISK:large, SECRET?]\nA  +3 -0  docs/README.md  [docs]\n3 file(s) · +42 -9 · dominant category: code",
			checks: [][]string{
				{ansiMod, ansiAdd, ansiDel, ansiTSky, ansiTWarn, ansiTErr},
				{ansiAdd, ansiText, ansiTBark},
				{ansiAdd, ansiDel, ansiTMeta},
			},
		},
		{
			name:  "pr summary",
			tool:  "git_ops",
			args:  `{"action":"pr_summary"}`,
			input: "## Summary\n\n- abc1234 fix thing\n\n| File | Category | +/- |\n| --- | --- | --- |\n| internal/cli/tui.go | code | +42 -9 |\n| docs/README.md | docs | +3 -0 |",
			checks: [][]string{
				{ansiEar},
				{},
				{ansiTDim},
				{},
				{ansiText, ansiTMeta},
				{ansiRim},
				{ansiText, ansiTSky, ansiAdd, ansiDel},
				{ansiText, ansiTBark, ansiAdd, ansiDel},
			},
		},
		{
			name:  "split commits",
			tool:  "git_ops",
			args:  `{"action":"split_commits"}`,
			input: "Staged changes grouped into commits:\n\n1. feat(cli): update tui\n   - internal/cli/tui.go\n2. test(cli): add coverage\n   - internal/cli/test/a_test.go",
			checks: [][]string{
				{ansiTDim},
				{},
				{ansiTLav, ansiTBark, ansiText},
				{ansiTDim, ansiTSky},
				{ansiTLav, ansiTBark},
				{ansiTDim, ansiTSky},
			},
		},
		{
			name:  "commit success",
			tool:  "git_commit",
			input: "Successfully committed with message: feat: x",
			checks: [][]string{
				{ansiTOk},
			},
		},
		{
			name:  "staging",
			tool:  "git_add",
			input: "Staged: a.go, b.go",
			checks: [][]string{
				{ansiTMeta, ansiAdd},
			},
		},
		{
			name:  "status after staging",
			tool:  "git_add",
			input: "Staged: new.txt\nA  new.txt",
			plain: "Staged: new.txt\nA new.txt",
			checks: [][]string{
				{ansiTMeta, ansiAdd},
				{ansiAdd, ansiText},
			},
		},
		{
			name:  "hunk staging",
			tool:  "git_ops",
			args:  `{"action":"stage_hunks"}`,
			input: "staged hunk(s) #0, #1 from internal/cli/tui.go\nM  +42 -9  internal/cli/tui.go  [code]",
			checks: [][]string{
				{ansiAdd, ansiTSky},
				{ansiMod, ansiAdd, ansiDel, ansiTSky},
			},
		},
		{
			name:  "unstage",
			tool:  "git_ops",
			args:  `{"action":"unstage"}`,
			input: "unstaged: internal/cli/tui.go",
			checks: [][]string{
				{ansiTMeta, ansiMod},
			},
		},
		{
			name:  "plain branches",
			tool:  "git_branches",
			input: "* main origin/main\n  develop origin/develop",
			checks: [][]string{
				{ansiEar, ansiTMeta},
				{ansiText, ansiTMeta},
			},
		},
		{
			name:  "ops branches",
			tool:  "git_ops",
			args:  `{"action":"branch","sub":"list"}`,
			input: "* main  origin/main  ahead 1  behind 2\n  develop  no upstream  ahead 0  behind 0",
			checks: [][]string{
				{ansiEar, ansiTMeta, ansiTOk, ansiTWarn},
				{ansiText, ansiTMeta, ansiTOk, ansiTWarn},
			},
		},
		{
			name:  "log",
			tool:  "git_log",
			input: "abc1234 (2026-01-01) Alice: fix: x",
			checks: [][]string{
				{ansiTBark, ansiTDim, ansiTMeta, ansiText},
			},
		},
		{
			name:  "blame",
			tool:  "git_ops",
			args:  `{"action":"blame_context"}`,
			input: "12 | abc1234 | Alice | 2026-01-01 | summary | func main() {}",
			checks: [][]string{
				{ansiTDim, ansiTBark, ansiText},
			},
		},
		{
			name:  "conflicts",
			tool:  "git_ops",
			args:  `{"action":"conflicts"}`,
			input: "internal/cli/tui.go (2 conflict block(s))\n=== OURS ===\nfunc main() {}\n=== BASE ===\n(missing stage)\n=== THEIRS ===\nfunc other() {}",
			checks: [][]string{
				{ansiTErr, ansiTMeta},
				{ansiTSky},
				{ansiTDim},
				{ansiTMeta},
				{ansiTDim},
				{ansiTLav},
				{ansiTDim},
			},
		},
		{
			name:  "backups",
			tool:  "git_ops",
			args:  `{"action":"backups"}`,
			input: "refs/koala/backup/branch-main  abcd1234  2026-01-01\n  restore files:  git stash apply abcd1234\n  restore branch: git switch -c restore-abcd1234 abcd1234",
			checks: [][]string{
				{ansiTBark, ansiTDim},
				{ansiTMeta, ansiTSky},
				{ansiTMeta, ansiTSky},
			},
		},
		{
			name:  "stash list",
			tool:  "git_ops",
			args:  `{"action":"stash","sub":"list"}`,
			input: "stash@{0} WIP on main: x",
			checks: [][]string{
				{ansiTBark, ansiText},
			},
		},
		{
			name:  "remote messages",
			tool:  "git_push",
			input: "Successfully pushed to remote (protected branch)\n! protected branch\nnon-fast-forward\nfailed to push",
			checks: [][]string{
				{ansiTOk, ansiTWarn},
				{ansiTWarn},
				{ansiTWarn},
				{ansiTErr},
			},
		},
		{
			name:  "switch branch",
			tool:  "git_switch",
			input: "Switched to feature/x\nswitched to main",
			checks: [][]string{
				{ansiTOk, ansiEar},
				{ansiTOk, ansiEar},
			},
		},
		{
			name:  "read file summary",
			tool:  "read_file",
			input: "12 lines internal/cli/tui.go",
			checks: [][]string{
				{ansiTMeta, ansiTSky},
			},
		},
		{
			name:  "list dir",
			tool:  "list_dir",
			input: "internal (dir, 4096 bytes)\nmain.go (file, 120 bytes)",
			checks: [][]string{
				{ansiTSky, ansiTDim},
				{ansiText, ansiTDim},
			},
		},
		{
			name:  "grep",
			tool:  "grep",
			args:  `{"pattern":"main"}`,
			input: "internal/cli/tui.go:3:func main() {}\ninternal/cli/tui.go:9:main loop",
			checks: [][]string{
				{ansiTSky, ansiTDim, ansiText, ansiGrepBg, ansiHoney},
				{ansiTSky, ansiTDim, ansiGrepBg, ansiHoney},
			},
		},
		{
			name:  "grep case insensitive",
			tool:  "grep",
			args:  `{"pattern":"MAIN","case_insensitive":true}`,
			input: "a.go:1:func main() {}",
			checks: [][]string{
				{ansiGrepBg, ansiHoney},
			},
		},
		{
			name:  "grep invalid regex is literal",
			tool:  "grep",
			args:  `{"pattern":"["}`,
			input: "a.go:1:value [ x",
			checks: [][]string{
				{ansiGrepBg, ansiHoney},
			},
		},
		{
			name:  "write file",
			tool:  "write_file",
			input: "Successfully wrote 120 bytes to cmd/main.go (created: true)",
			checks: [][]string{
				{ansiTMeta, ansiTOk},
			},
		},
		{
			name:  "readme write",
			tool:  "readme_generate",
			args:  `{"mode":"write"}`,
			input: "wrote README.md (42 lines, 1200 bytes, created: false)",
			checks: [][]string{
				{ansiTMeta, ansiTOk},
			},
		},
		{
			name:  "readme scan json",
			tool:  "readme_generate",
			args:  `{"mode":"scan"}`,
			input: "  \"name\": \"koala\",\n  \"routes\": 3,\n  \"migrations\": true,\n  \"frameworks\": null",
			checks: [][]string{
				{ansiTBark, ansiText},
				{ansiTBark, ansiTSky},
				{ansiTBark, ansiTLav},
				{ansiTBark, ansiTLav},
			},
		},
		{
			name:  "fallback",
			tool:  "shell",
			input: "built target with 42 files in internal/cli/tui.go",
			checks: [][]string{
				{ansiTDim, ansiTSky},
			},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			var args json.RawMessage
			if testCase.args != "" {
				args = json.RawMessage(testCase.args)
			}
			output := render.FormatToolOutput(testCase.tool, args, testCase.input)
			require.Len(t, output, len(testCase.checks), "one styled line per input line")
			for i, wanted := range testCase.checks {
				for _, marker := range wanted {
					assert.Contains(t, output[i], marker, "line %d: %q", i, ansi.Strip(output[i]))
				}
			}
			assert.Equal(t, toolFormatPlain(testCase), ansi.Strip(strings.Join(output, "\n")),
				"colouring must not change the text")
		})
	}
}

func toolFormatPlain(tc toolFormatCase) string {
	if tc.plain != "" {
		return tc.plain
	}
	return render.Sanitize(tc.input)
}

func TestFormatToolOutputSanitizes(t *testing.T) {
	output := render.FormatToolOutput("git_diff", nil, "+ok\x1b[2J\r\n-done")
	assert.Equal(t, render.Sanitize("+ok\x1b[2J\r\n-done"), ansi.Strip(strings.Join(output, "\n")))
}
