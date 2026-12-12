package tui

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/pkg/gitsec"
)

const (
	maxInputRows = 10
	maxMenuRows  = 8
	maxUndo      = 100
	suggestion   = "commit my changes"
	// dialogGuard ignores keys typed just before a permission dialog appeared.
	dialogGuard  = 200 * time.Millisecond
	confirmAgain = 2 * time.Second
)

type (
	eventMsg          struct{ event assistant.Event }
	turnEndMsg        struct{ err error }
	tickMsg           struct{}
	repaintMsg        struct{}
	filesMsg          []string
	settingsMsg       struct{ err error }
	gitSnapshotMsg    struct{ snapshot gitSnapshot }
	githubSnapshotMsg struct{ snapshot githubSnapshot }
	githubPollMsg     struct{}
	repoChangedMsg    struct{}
	highlightMsg      struct{}
	securityMsg       struct {
		findings []gitsec.Finding
		at       time.Time
		err      error
	}
	securityDueMsg  struct{}
	securityPollMsg struct{}
	ignoreStampMsg  struct{ stamp string }
	turnMsg         struct {
		events <-chan assistant.Event
		err    error
	}
)

// gitReload tracks the single snapshot load and at most one merged follow-up.
type gitReload struct {
	loaded   bool
	inFlight bool
	queued   bool
}

// editorState is the mutable input history and editing state.
type editorState struct {
	history      []string
	historyIndex int
	draft        string
	undo         []string
	killed       string
	lastEsc      time.Time
	lastQuit     time.Time
	hint         string
}

// menuState is the completion menu and the repository files it draws from.
type menuState struct {
	items    []menuItem
	cursor   int
	closed   bool
	showHelp bool
	files    []string
}

// searchState is the ctrl+r history search.
type searchState struct {
	active bool
	query  string
	skip   int
}

// turnState tracks one assistant turn and the animation shown while it runs.
type turnState struct {
	cancel      context.CancelFunc
	events      <-chan assistant.Event
	interrupted bool
	started     time.Time
	frame       int
	md          *render.Markdown
	inText      bool
	away        bool
	ranTool     bool
	toolCount   int
	queue       []string
	pendingCmd  string
	lastOutput  string
	rollback    string
	offerRoll   bool
	inspectDone bool
	usage       assistant.Usage
	status      *statusPicker
	turns       int
	// inlineRaw is the current turn's printed output, so the inline pager can
	// show it without a viewport.
	inlineRaw strings.Builder
}

// repaintState remembers what was last painted so the periodic full repaint
// only runs when the content changed.
type repaintState struct {
	lastView    string
	noticeShown bool
}

// splitState is everything only the split layout needs.
type splitState struct {
	enabled       bool
	transcript    []transcriptBlock
	viewport      viewport.Model
	autoScroll    bool
	sidebar       bool
	side          sidebarState
	answerRaw     strings.Builder
	lastAnswer    string
	lastRendered  string
	clipboard     clipboardWriter
	pendingAction string
	pendingArgs   json.RawMessage
	// cardEnd is the last content line of the open permission card, or -1.
	cardEnd int
	// dialogScrolled is the opened time of the dialog already brought into
	// view, so later renders leave the user's scroll alone.
	dialogScrolled time.Time
}

// Options configures the interactive session.
type Options struct {
	// Settings builds the interactive settings command (auth, provider,
	// model) that temporarily takes over the terminal.
	Settings func(kind, arg string) (*exec.Cmd, error)
}

type model struct {
	ctx   context.Context
	app   *app.App
	opts  Options
	print func(string)
	// now is the clock used while rendering. Production leaves it at
	// time.Now; tests inject a fixed clock so spinners and status phrases are
	// reproducible.
	now func() time.Time

	width, height int
	input         textarea.Model
	perm          permissions
	dialog        *dialog
	pager         pagerState
	editor        editorState
	menu          menuState
	search        searchState
	turn          turnState
	repaint       repaintState
	git           gitSnapshot
	defaultBranch defaultBranchCache
	reload        gitReload
	watch         <-chan struct{}
	split         splitState
	githubPolling bool
	audit         auditThrottle
}

func newModel(ctx context.Context, application *app.App, opts Options, print func(string)) *model {
	input := textarea.New()
	input.Placeholder = `Ask koala something, e.g. "commit my changes" (tab)`
	input.ShowLineNumbers = false
	input.CharLimit = 0
	input.MaxHeight = 0
	input.SetPromptFunc(2, func(line int) string {
		if line == 0 {
			return "> "
		}
		return "  "
	})
	input.FocusedStyle = textarea.Style{
		Prompt: theme.Styles.EarBold, Placeholder: theme.Styles.Fur,
		Text: lipgloss.NewStyle(), CursorLine: lipgloss.NewStyle(),
	}
	input.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter", "ctrl+j"))
	input.KeyMap.WordForward.SetKeys("alt+right", "ctrl+right", "alt+f")
	input.KeyMap.WordBackward.SetKeys("alt+left", "ctrl+left", "alt+b")
	input.SetHeight(1)
	input.Focus()

	m := &model{
		ctx: ctx, app: application, opts: opts, print: print, now: time.Now,
		width: app.TermWidth(), height: 24,
		input: input,
		perm:  permissions{allowed: map[string]bool{}},
		turn: turnState{
			md:     render.NewMarkdown(0),
			status: newStatusPicker(application.Cfg.UI.StatusLang, time.Now().UnixNano()),
		},
		split: splitState{
			autoScroll: true, sidebar: true,
			clipboard: systemClipboard,
		},
	}
	m.split.viewport = viewport.New(80, 10)
	m.split.viewport.MouseWheelEnabled = true
	m.resize()
	return m
}
func (m *model) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, m.loadFiles, m.loadGit(), m.loadGitHub(), m.loadSecurity(),
		m.watchIgnores(), m.securityPoll(), waitRepo(m.watch), m.repaintTick())
}

// repaintInterval reads ui.repaint_interval. Zero disables the periodic
// repaint; a model built without configuration behaves as if it were off.
func (m *model) repaintInterval() time.Duration {
	if m.app == nil || m.app.Cfg == nil {
		return 0
	}
	interval := m.app.Cfg.UI.RepaintInterval
	if interval < 0 {
		return 0
	}
	return interval
}

// repaintTick schedules the next periodic repaint, or does nothing when the
// interval is disabled.
func (m *model) repaintTick() tea.Cmd {
	interval := m.repaintInterval()
	if interval <= 0 {
		return nil
	}
	return tea.Tick(interval, func(time.Time) tea.Msg { return repaintMsg{} })
}

// repaintNow forces a full redraw and remembers the frame that was painted.
func (m *model) repaintNow() tea.Cmd {
	m.repaint.lastView = m.View()
	return tea.ClearScreen
}

func (m *model) loadFiles() tea.Msg {
	tree, err := m.app.Repo.Tree(m.ctx, m.app.RepoRoot)
	if err != nil {
		return nil
	}
	var files filesMsg
	for _, entry := range tree.Entries {
		if !entry.IsDir {
			files = append(files, entry.Path)
		}
	}
	return files
}
func (m *model) working() bool { return m.turn.cancel != nil }

// currentTime reads the render clock, falling back to the wall clock when a
// model was built without one.
func (m *model) currentTime() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}
func (m *model) resize() {
	inputWidth := m.width - 1
	if m.split.enabled {
		inputWidth = m.width - 2
	}
	m.input.SetWidth(max(inputWidth, 10))
	m.turn.md.SetWidth(m.width)
	m.fitInput()
	if m.split.enabled {
		m.syncViewport()
	}
}

// fitInput grows the box with its content.
func (m *model) fitInput() {
	rows, width := 0, max(m.input.Width(), 1)
	for _, line := range strings.Split(m.input.Value(), "\n") {
		rows += lipgloss.Width(line)/width + 1
	}
	m.input.SetHeight(min(rows, maxInputRows))
}

func (m *model) SetInput(value string) {
	m.input.SetHeight(maxInputRows)
	m.input.SetValue(value)
	m.fitInput()
	m.refreshMenu()
}

// mentions returns the known files named as @path.
func (m *model) mentions(text string) []string {
	known := make(map[string]bool, len(m.menu.files))
	for _, file := range m.menu.files {
		known[file] = true
	}
	var out []string
	for _, word := range strings.Fields(text) {
		if path, ok := strings.CutPrefix(word, "@"); ok && known[strings.TrimRight(path, ".,;:?!")] {
			out = append(out, strings.TrimRight(path, ".,;:?!"))
		}
	}
	return out
}
