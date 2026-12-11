// Package theme holds Koala's Night Fur palette and the lipgloss styles built
// from it. It imports only lipgloss, so rendering code can depend on it without
// pulling in terminal, repository, or configuration packages.
package theme

import "github.com/charmbracelet/lipgloss"

// Night Fur: the conversation palette.
var (
	Line   = lipgloss.Color("#2A2F36")
	Nose   = lipgloss.Color("#2B2F36")
	Ear    = lipgloss.Color("#E8A0A8")
	Fur    = lipgloss.Color("#9AA5B1")
	Bark   = lipgloss.Color("#C9A27E")
	Text   = lipgloss.Color("#E6E8EB")
	Sprout = lipgloss.Color("#8FCB7A")
	Honey  = lipgloss.Color("#E3B75A")
	Ember  = lipgloss.Color("#E7766B")
	Rim    = lipgloss.Color("#4A515B") // box borders: visible on dark and light themes
	Shade  = lipgloss.Color("#7C8794") // tool output, dimmer than answers
	Sky    = lipgloss.Color("#7FB3E0") // read: files, search, scans
)

// Tool palette: brighter colours for everything a tool prints.
var Tool = struct {
	Meta, Dim, Bark, Sky, Lav, Write, Code, Check, Git, GitHub, Sec, Undo, Merge lipgloss.Color
}{
	Meta:   lipgloss.Color("#C8D1DB"),
	Dim:    lipgloss.Color("#B0BAC5"),
	Bark:   lipgloss.Color("#FFB86B"),
	Sky:    lipgloss.Color("#4FC3FF"),
	Lav:    lipgloss.Color("#C792EA"),
	Write:  lipgloss.Color("#FFD54A"),
	Code:   lipgloss.Color("#3DD6C6"),
	Check:  lipgloss.Color("#FFE066"),
	Git:    lipgloss.Color("#FF8A3D"),
	GitHub: lipgloss.Color("#A371F7"),
	Sec:    lipgloss.Color("#FF5D5D"),
	Undo:   lipgloss.Color("#8AB4FF"),
	Merge:  lipgloss.Color("#FF7A59"),
}

// Diff palette: vivid colours so changes stand out from prose.
var Diff = struct {
	Add, Del, Mod, Hunk, AddBg, DelBg, LineAddBg, LineDelBg lipgloss.Color
}{
	Add:       lipgloss.Color("#56D364"),
	Del:       lipgloss.Color("#FF7B72"),
	Mod:       lipgloss.Color("#F2CC60"),
	Hunk:      lipgloss.Color("#79C0FF"),
	AddBg:     lipgloss.Color("#12261E"),
	DelBg:     lipgloss.Color("#2D1518"),
	LineAddBg: lipgloss.Color("#1F3A2C"),
	LineDelBg: lipgloss.Color("#3A1F1F"),
}

// Surface palette: span and card backgrounds. They never fill a panel.
var Surface = struct {
	GrepBg, CodeBg, User, UserBand lipgloss.Color
}{
	GrepBg:   lipgloss.Color("#3A3320"),
	CodeBg:   lipgloss.Color("#24272D"),
	User:     lipgloss.Color("#2A2D33"),
	UserBand: lipgloss.Color("#262B33"),
}

// Styles are the ready-made lipgloss styles. The old internal/cli names map
// one to one:
//
//	bold        -> Styles.Bold          italic      -> Styles.Italic
//	earS        -> Styles.Ear           earB        -> Styles.EarBold
//	lineS       -> Styles.Line          noseBar     -> Styles.NoseBar
//	barkS       -> Styles.Bark          furS        -> Styles.Fur
//	textS       -> Styles.Text          shadeS      -> Styles.Shade
//	shadeI      -> Styles.ShadeItalic   rimS        -> Styles.Rim
//	skyLink     -> Styles.SkyLink       codeStyle   -> Styles.Code
//	grepHit     -> Styles.GrepHit       sproutS     -> Styles.Sprout
//	emberS      -> Styles.Ember         honeyS      -> Styles.Honey
//	userStyle   -> Styles.User          userBand    -> Styles.UserBand
//	userBar     -> Styles.UserBar       addLineStyle-> Styles.LineDiffAdd
//	delLineStyle-> Styles.LineDiffDel
//	tMetaS      -> Styles.ToolMeta      tDimS       -> Styles.ToolDim
//	tDimI       -> Styles.ToolDimItalic tBarkS      -> Styles.ToolBark
//	tSkyS       -> Styles.ToolSky       tSkyB       -> Styles.ToolSkyBold
//	tLavS       -> Styles.ToolLav       tLavB       -> Styles.ToolLavBold
//	tOkS        -> Styles.ToolOK        tWarnS      -> Styles.ToolWarn
//	tErrS       -> Styles.ToolError     gitB        -> Styles.ToolGitBold
//	addS, tOkB  -> Styles.DiffAdd       modS, tWarnB-> Styles.DiffMod
//	delS, tErrB -> Styles.DiffDel       hunkS       -> Styles.DiffHunk
//	addLineS    -> Styles.DiffAddLine   delLineS    -> Styles.DiffDelLine
//
// The three duplicate pairs (tOkB/addS, tWarnB/modS, tErrB/delS) now share one
// name each: DiffAdd, DiffMod, DiffDel.
var Styles = struct {
	Bold, Italic lipgloss.Style

	Ear, EarBold   lipgloss.Style
	Line, NoseBar  lipgloss.Style
	Bark, Fur      lipgloss.Style
	Text, TextBold lipgloss.Style
	Shade          lipgloss.Style
	ShadeItalic    lipgloss.Style
	Rim, SkyLink   lipgloss.Style
	Code, GrepHit  lipgloss.Style
	Sprout, Ember  lipgloss.Style
	Honey          lipgloss.Style

	User, UserBand, UserBar lipgloss.Style

	LineDiffAdd, LineDiffDel lipgloss.Style

	ToolMeta, ToolMetaBold lipgloss.Style
	ToolDim, ToolDimItalic lipgloss.Style
	ToolBark               lipgloss.Style
	ToolSky, ToolSkyBold   lipgloss.Style
	ToolLav, ToolLavBold   lipgloss.Style
	ToolOK, ToolWarn       lipgloss.Style
	ToolError, ToolGitBold lipgloss.Style
	ToolGitHubBold         lipgloss.Style
	ToolCodeBold           lipgloss.Style
	ToolCheckBold          lipgloss.Style

	DiffAdd, DiffDel, DiffMod, DiffHunk lipgloss.Style
	DiffAddLine, DiffDelLine            lipgloss.Style
}{
	Bold:   lipgloss.NewStyle().Bold(true),
	Italic: lipgloss.NewStyle().Italic(true),

	Ear:      lipgloss.NewStyle().Foreground(Ear),
	EarBold:  lipgloss.NewStyle().Bold(true).Foreground(Ear),
	Line:     lipgloss.NewStyle().Foreground(Line),
	NoseBar:  lipgloss.NewStyle().Background(Nose).Foreground(Text),
	Bark:     lipgloss.NewStyle().Foreground(Bark),
	Fur:      lipgloss.NewStyle().Foreground(Fur),
	Text:     lipgloss.NewStyle().Foreground(Text),
	TextBold: lipgloss.NewStyle().Bold(true).Foreground(Text),
	Shade:    lipgloss.NewStyle().Foreground(Shade),
	ShadeItalic: lipgloss.NewStyle().
		Foreground(Shade).Italic(true),
	Rim:     lipgloss.NewStyle().Foreground(Rim),
	SkyLink: lipgloss.NewStyle().Foreground(Sky).Underline(true),
	Code:    lipgloss.NewStyle().Background(Surface.CodeBg).Foreground(Bark),
	GrepHit: lipgloss.NewStyle().Background(Surface.GrepBg).Foreground(Honey).Bold(true),
	Sprout:  lipgloss.NewStyle().Foreground(Sprout),
	Ember:   lipgloss.NewStyle().Foreground(Ember),
	Honey:   lipgloss.NewStyle().Foreground(Honey),

	User:     lipgloss.NewStyle().Background(Surface.User).Foreground(Text),
	UserBand: lipgloss.NewStyle().Background(Surface.UserBand).Foreground(Text),
	UserBar:  lipgloss.NewStyle().Foreground(Fur).Background(Surface.UserBand),

	LineDiffAdd: lipgloss.NewStyle().Background(Diff.LineAddBg).Foreground(Sprout),
	LineDiffDel: lipgloss.NewStyle().Background(Diff.LineDelBg).Foreground(Ember),

	ToolMeta:       lipgloss.NewStyle().Foreground(Tool.Meta),
	ToolMetaBold:   lipgloss.NewStyle().Bold(true).Foreground(Tool.Meta),
	ToolDim:        lipgloss.NewStyle().Foreground(Tool.Dim),
	ToolDimItalic:  lipgloss.NewStyle().Foreground(Tool.Dim).Italic(true),
	ToolBark:       lipgloss.NewStyle().Foreground(Tool.Bark),
	ToolSky:        lipgloss.NewStyle().Foreground(Tool.Sky),
	ToolSkyBold:    lipgloss.NewStyle().Bold(true).Foreground(Tool.Sky),
	ToolLav:        lipgloss.NewStyle().Foreground(Tool.Lav),
	ToolLavBold:    lipgloss.NewStyle().Bold(true).Foreground(Tool.Lav),
	ToolOK:         lipgloss.NewStyle().Foreground(Diff.Add),
	ToolWarn:       lipgloss.NewStyle().Foreground(Diff.Mod),
	ToolError:      lipgloss.NewStyle().Foreground(Diff.Del),
	ToolGitBold:    lipgloss.NewStyle().Bold(true).Foreground(Tool.Git),
	ToolGitHubBold: lipgloss.NewStyle().Bold(true).Foreground(Tool.GitHub),
	ToolCodeBold:   lipgloss.NewStyle().Bold(true).Foreground(Tool.Code),
	ToolCheckBold:  lipgloss.NewStyle().Bold(true).Foreground(Tool.Check),
	DiffAdd:        lipgloss.NewStyle().Bold(true).Foreground(Diff.Add),
	DiffDel:        lipgloss.NewStyle().Bold(true).Foreground(Diff.Del),
	DiffMod:        lipgloss.NewStyle().Bold(true).Foreground(Diff.Mod),
	DiffHunk:       lipgloss.NewStyle().Bold(true).Foreground(Diff.Hunk),
	DiffAddLine:    lipgloss.NewStyle().Foreground(Diff.Add).Background(Diff.AddBg),
	DiffDelLine:    lipgloss.NewStyle().Foreground(Diff.Del).Background(Diff.DelBg),
}
