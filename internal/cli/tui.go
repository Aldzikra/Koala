package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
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
	"github.com/aldzikra/koala/internal/session"
	toolpkg "github.com/aldzikra/koala/internal/tool"
	"github.com/aldzikra/koala/pkg/git"
)

// permissionMode decides which tools run without asking. It lasts for this
// process only, so a new session always starts by asking.
type permissionMode int

const (
	modeAsk permissionMode = iota
	modeEdits
	modePlan
	modeAll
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
	eventMsg       struct{ event assistant.Event }
	turnEndMsg     struct{ err error }
	tickMsg        struct{}
	filesMsg       []string
	settingsMsg    struct{ err error }
	gitSnapshotMsg struct{ snapshot gitSnapshot }
	turnMsg        struct {
		events <-chan assistant.Event
		err    error
	}
)

// fileState is one path shown in the sidebar.
type fileState struct {
	Path  string
	Index string
	Work  string
}

// gitSnapshot is the display state of the repository, refreshed off the UI
// goroutine so View never runs git.
type gitSnapshot struct {
	isRepo    bool
	branch    string
	upstream  string
	base      string
	ahead     int
	behind    int
	staged    int
	modified  int
	deleted   int
	noCommits bool
	backups   int
	files     []fileState
}

// dialog is an open permission question.
type dialog struct {
	req          app.ConfirmRequest
	cursor       int
	opened       time.Time
	confirmInput string   // branch name typed for a destructive action
	preview      []string // computed once, so View never touches the filesystem
}

// permissions holds the process-wide answer policy for tool calls.
type permissions struct {
	mode    permissionMode
	allowed map[string]bool // tools allowed for the rest of this process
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
	usage       assistant.Usage
	status      *statusPicker
	turns       int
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
}

type model struct {
	ctx   context.Context
	app   *app.App
	print func(string)
	// now is the clock used while rendering. Production leaves it at
	// time.Now; tests inject a fixed clock so spinners and status phrases are
	// reproducible.
	now func() time.Time

	width, height int
	input         textarea.Model
	perm          permissions
	dialog        *dialog
	editor        editorState
	menu          menuState
	search        searchState
	turn          turnState
	git           gitSnapshot
	split         splitState
}

func newModel(ctx context.Context, application *app.App, print func(string)) *model {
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
		ctx: ctx, app: application, print: print, now: time.Now,
		width: termWidth(), height: 24,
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

func (m *model) Init() tea.Cmd { return tea.Batch(textarea.Blink, m.loadFiles, m.loadGit()) }

// loadGit refreshes the status bar snapshot without blocking View.
func (m *model) loadGit() tea.Cmd {
	root := m.app.RepoRoot
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 2*time.Second)
		defer cancel()
		snapshot, err := git.New(root).StatusSnapshot(ctx)
		if err != nil {
			return gitSnapshotMsg{}
		}
		backups, _ := git.New(root).ListBackups(ctx)
		files := make([]fileState, 0, len(snapshot.Files))
		for _, file := range snapshot.Files {
			files = append(files, fileState{Path: file.Path, Index: file.Index, Work: file.Work})
		}
		return gitSnapshotMsg{snapshot: gitSnapshot{
			isRepo:    true,
			branch:    snapshot.Branch,
			upstream:  snapshot.Upstream,
			base:      snapshot.Base,
			ahead:     snapshot.Ahead,
			behind:    snapshot.Behind,
			staged:    snapshot.Staged,
			modified:  snapshot.Modified,
			deleted:   snapshot.Deleted,
			noCommits: snapshot.NoCommits,
			backups:   len(backups),
			files:     files,
		}}
	}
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

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
		return m, nil
	case filesMsg:
		m.menu.files = msg
		return m, nil
	case gitSnapshotMsg:
		m.git = msg.snapshot
		return m, nil
	case tickMsg:
		if !m.working() {
			return m, nil
		}
		m.turn.frame++
		if m.split.enabled {
			m.syncViewport()
		}
		return m, tick()
	case turnMsg:
		if msg.err != nil {
			return m, m.endTurn(msg.err)
		}
		m.turn.events = msg.events
		return m, m.wait()
	case eventMsg:
		return m, m.handleEvent(msg.event)
	case app.ConfirmRequest:
		return m, m.handleConfirm(msg)
	case turnEndMsg:
		return m, m.endTurn(msg.err)
	case settingsMsg:
		m.turn.away = false
		if err := m.app.Reload(m.ctx); err != nil {
			msg.err = err
		}
		if msg.err != nil {
			m.emit("  └─ " + theme.Styles.Fur.Render("nothing changed"))
			return m, nil
		}
		active := m.app.Cfg.Active()
		m.emit("  └─ " + theme.Styles.Sprout.Render("using "+active.Name+" · "+render.Sanitize(active.Model)))
		return m, nil
	case tea.MouseMsg:
		return m, m.handleMouse(msg)
	case tea.KeyMsg:
		return m, m.handleKey(msg)
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// --- turn ---------------------------------------------------------------

func tick() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

// begin starts a turn whose events come from start, which may block.
func (m *model) begin(start func(context.Context) (<-chan assistant.Event, error)) tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	m.turn.cancel = cancel
	m.turn.interrupted, m.turn.inText, m.turn.ranTool = false, false, false
	m.turn.toolCount = 0
	m.turn.turns++
	m.clearFinishedPlan()
	m.split.answerRaw.Reset()
	m.turn.started = time.Now()
	m.turn.status.Set(phaseThinking, m.turn.started)
	m.turn.md = render.NewMarkdown(m.width)
	return tea.Batch(tick(), func() tea.Msg {
		events, err := start(ctx)
		return turnMsg{events: events, err: err}
	})
}

// wait delivers the next event or permission request. One wait is outstanding
// at a time, which keeps output in order.
func (m *model) wait() tea.Cmd {
	events, confirms := m.turn.events, m.app.Confirms
	return func() tea.Msg {
		select {
		case req := <-confirms:
			return req
		case event, ok := <-events:
			if !ok {
				return turnEndMsg{}
			}
			return eventMsg{event}
		}
	}
}

func (m *model) handleEvent(event assistant.Event) tea.Cmd {
	switch event.Type {
	case assistant.EventToken:
		if !m.turn.interrupted && strings.TrimSpace(event.Text) != "" {
			m.turn.status.Set(phaseWriting, time.Now())
		}
		m.split.answerRaw.WriteString(event.Text)
		if m.split.enabled {
			m.appendAnswer(event.Text)
		} else {
			m.printText(m.turn.md.Write(event.Text))
		}
	case assistant.EventToolCall:
		m.endText()
		m.turn.toolCount++
		m.planCall(event.Tool, event.Args)
		if !m.turn.interrupted {
			m.turn.status.Set(phaseForTool(event.Tool, event.Args), time.Now())
		}
		m.emitToolCall(event.Tool, event.Args)
	case assistant.EventToolResult:
		m.turn.lastOutput, m.turn.ranTool = event.Text, true
		m.planResult(event.Tool, event.Text, event.Failed)
		if !m.turn.interrupted {
			m.turn.status.Set(phaseThinking, time.Now())
		}
		m.emitToolResult(event.Tool, event.Args, event.Text, event.Failed)
		if isGitTool(event.Tool) {
			return tea.Batch(m.loadGit(), m.wait())
		}
	case assistant.EventDone:
		if event.Usage != nil {
			m.turn.usage = *event.Usage
		}
	case assistant.EventError:
		err := errors.New("stream failed")
		if event.Err != nil {
			err = fmt.Errorf("%s: %s", event.Err.Kind, event.Err.Message)
		}
		return m.endTurn(err)
	}
	return m.wait()
}

// isGitTool reports whether a finished tool may have changed repository state.
func isGitTool(name string) bool {
	return name == "git_ops" || strings.HasPrefix(name, "git_")
}

// printText moves finished lines into the scrollback, marking the first one.
func (m *model) printText(text string) {
	if !m.turn.inText {
		text = strings.TrimLeft(text, "\n")
		for strings.HasPrefix(text, "  \n") {
			text = strings.TrimPrefix(text, "  \n")
		}
		if text == "" {
			return
		}
		m.turn.inText = true
		text = "\n" + theme.Styles.EarBold.Render("koala ›") + " " + strings.TrimPrefix(text, "  ")
	}
	if text != "" {
		m.emit(strings.TrimSuffix(text, "\n"))
	}
}

func (m *model) endText() {
	if m.split.enabled {
		m.finishAnswer()
	} else {
		m.printText(m.turn.md.Flush())
		if strings.TrimSpace(m.split.answerRaw.String()) != "" {
			m.split.lastAnswer = render.Sanitize(m.split.answerRaw.String())
		}
	}
	m.split.answerRaw.Reset()
	m.turn.md = render.NewMarkdown(m.width)
	m.turn.inText = false
}

func (m *model) endTurn(err error) tea.Cmd {
	if !m.working() {
		return nil
	}
	elapsed := max(int(time.Since(m.turn.started).Seconds()), 1)
	m.endText()
	m.turn.cancel()
	if m.dialog != nil {
		m.dialog.req.Reply <- false
		m.dialog = nil
	}
	m.turn.status.Restore(time.Now())
	if m.split.enabled {
		m.input.Focus()
	}
	m.turn.cancel, m.turn.events = nil, nil
	draft := m.turn.pendingCmd
	m.turn.pendingCmd = ""

	if err == nil && !m.turn.interrupted && m.turn.ranTool && m.turn.toolCount > 0 {
		plural := "tools"
		if m.turn.toolCount == 1 {
			plural = "tool"
		}
		m.emit(theme.Styles.Fur.Render(fmt.Sprintf("└─ done in %ds · %d %s", elapsed, m.turn.toolCount, plural)))
	}

	switch {
	case m.turn.interrupted:
		m.emit("  └─ " + theme.Styles.Ember.Render("Interrupted") + theme.Styles.Fur.Render(" · what should Koala do instead?"))
		draft = strings.TrimSpace(strings.Join(append(m.turn.queue, draft, m.input.Value()), "\n"))
		m.turn.queue = nil
		m.SetInput(draft)
	case err != nil:
		m.emit("  └─ " + errorLine(err.Error()))
		if m.turn.ranTool {
			m.emit("     " + theme.Styles.Fur.Render(`finished steps are kept; say "continue" to pick up from here`))
		}
		if len(m.turn.queue) > 0 {
			m.SetInput(strings.TrimSpace(strings.Join(append(m.turn.queue, m.input.Value()), "\n")))
			m.turn.queue = nil
		}
	case len(m.turn.queue) > 0:
		var cmds []tea.Cmd
		for len(m.turn.queue) > 0 && !m.working() {
			next := m.turn.queue[0]
			m.turn.queue = m.turn.queue[1:]
			cmds = append(cmds, m.submit(next))
		}
		return tea.Batch(cmds...)
	}
	return tea.Batch(m.loadFiles, m.loadGit())
}

func (m *model) interrupt() {
	if !m.working() {
		return
	}
	m.turn.interrupted = true
	m.turn.status.Set(phaseStopping, time.Now())
	if m.dialog != nil {
		m.dialog.req.Reply <- false
		m.dialog = nil
	}
	m.turn.cancel()
}

// --- permissions --------------------------------------------------------

// autoAnswer reports whether a tool can be answered without asking.
func (m *model) autoAnswer(req app.ConfirmRequest) (allow, decided bool) {
	switch {
	case m.turn.interrupted:
		return false, true
	case m.perm.mode == modePlan:
		// Read-only actions never ask in the first place. If a tool is
		// argument-dependent, honour its read-only verdict explicitly.
		if m.app.Tools != nil {
			if t, ok := m.app.Tools.Get(req.Tool); ok && !toolpkg.NeedsConfirmation(t, req.Args) {
				return true, true
			}
		}
		return false, true
	case m.perm.mode == modeAll, m.perm.allowed[req.Tool], m.perm.mode == modeEdits && req.Tool == "write_file":
		return true, true
	}
	return false, false
}

func (m *model) handleConfirm(req app.ConfirmRequest) tea.Cmd {
	if allow, decided := m.autoAnswer(req); decided {
		req.Reply <- allow
		return m.wait()
	}
	m.endText()
	if req.Slash == "/commit" {
		// Refusing /commit puts the message back in the input for editing.
		m.turn.pendingCmd = "/commit " + app.CommitMessage(req.Args)
	}
	inner := max(min(m.width, 96), 40) - 2
	m.dialog = &dialog{
		req:     req,
		opened:  time.Now(),
		preview: previewLines(m.ctx, m.app, req.Tool, req.Args, inner-4),
	}
	if m.split.enabled {
		m.input.Blur()
		m.syncViewport()
	}
	m.turn.status.Set(phaseWaiting, time.Now())
	return nil
}

func dialogOptions(string) []string {
	return []string{
		"[y] allow",
		"[t] always for this tool",
		"[a] allow all",
		"[n] no, tell koala",
	}
}

func (m *model) answer(choice int) tea.Cmd {
	d := m.dialog
	if d == nil {
		return nil
	}
	if choice == 0 && m.destructiveBlocked() {
		return nil
	}
	m.dialog = nil
	switch choice {
	case 1:
		m.perm.allowed[d.req.Tool] = true
	case 2:
		m.perm.mode = modeAll
	case 3:
		m.dialog = d
		m.interrupt()
		return m.wait()
	}
	m.turn.status.Restore(time.Now())
	m.turn.pendingCmd = ""
	if m.split.enabled {
		m.input.Focus()
		m.syncViewport()
	}
	d.req.Reply <- true
	return m.wait()
}

func (m *model) dialogKey(msg tea.KeyMsg) tea.Cmd {
	if time.Since(m.dialog.opened) < dialogGuard {
		return nil
	}
	name := m.dialog.req.Tool
	if _, destructive := dialogDestructive(m.dialog.req); destructive {
		// Typing the branch name takes precedence over the y/t/a/n hotkeys.
		switch msg.String() {
		case "esc", "ctrl+c":
			return m.answer(3)
		case "backspace":
			if runes := []rune(m.dialog.confirmInput); len(runes) > 0 {
				m.dialog.confirmInput = string(runes[:len(runes)-1])
			}
			return nil
		case "ctrl+u":
			m.dialog.confirmInput = ""
			return nil
		}
		switch msg.Type {
		case tea.KeyRunes:
			m.dialog.confirmInput += string(msg.Runes)
			return nil
		case tea.KeySpace:
			m.dialog.confirmInput += " "
			return nil
		}
	}

	count := len(dialogOptions(name))
	switch msg.String() {
	case "up", "ctrl+p", "k":
		m.dialog.cursor = (m.dialog.cursor + count - 1) % count
	case "down", "ctrl+n", "j", "tab":
		m.dialog.cursor = (m.dialog.cursor + 1) % count
	case "enter":
		if m.dialog.cursor == 0 && m.destructiveBlocked() {
			return nil
		}
		return m.answer(m.dialog.cursor)
	case "1", "y":
		return m.answer(0)
	case "2", "t":
		return m.answer(1)
	case "3", "a":
		return m.answer(2)
	case "4", "n", "esc", "ctrl+c":
		return m.answer(3)
	case "shift+tab":
		// Same shortcut as the input: move to the next mode, then re-decide.
		m.cycleMode()
		if allow, decided := m.autoAnswer(m.dialog.req); decided && allow {
			return m.answer(0)
		}
	}
	return nil
}

func (m *model) cycleMode() {
	if m.perm.mode >= modePlan {
		m.perm.mode = modeAsk
		return
	}
	m.perm.mode++
}

// --- commands -----------------------------------------------------------

func (m *model) submit(text string) tea.Cmd {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	name, rest, _ := strings.Cut(text, " ")
	isCommand := strings.HasPrefix(text, "/") && !strings.Contains(name[1:], "/")
	if m.working() {
		m.turn.queue = append(m.turn.queue, text)
		return nil
	}
	if name != "/clear" {
		m.emitUser(text)
	}
	if !isCommand {
		return m.begin(func(ctx context.Context) (<-chan assistant.Event, error) {
			return m.app.Assistant.Stream(ctx, assistant.ChatInput{
				RepoRoot: m.app.Cfg.RepoRoot,
				Message:  text,
				Files:    append(append([]string(nil), m.app.Files...), m.Mentions(text)...),
			})
		})
	}

	switch name {
	case "/copy":
		m.CopyAnswer()
	case "/exit", "/quit":
		return tea.Quit
	case "/help":
		m.emit(renderHelp())
	case "/clear":
		if _, err := m.app.Sessions.Clear(m.ctx, m.app.Cfg.RepoRoot); err != nil {
			m.emit(errorLine(err.Error()))
			return nil
		}
		m.turn.usage = assistant.Usage{}
		m.turn.lastOutput = ""
		if m.split.enabled {
			// The split view draws from the transcript, so a new conversation
			// starts from an empty one instead of appending below the old.
			m.split.transcript = nil
			m.split.side = sidebarState{}
			m.turn.inText = false
			m.split.lastRendered = ""
			m.turn.turns = 0
			m.split.autoScroll = true
			m.split.viewport.GotoTop()
			m.emit(renderWelcome(m.ctx, m.app) + "\n  └─ " + theme.Styles.Fur.Render("started a new conversation"))
			m.syncViewport()
			return tea.Batch(tea.ClearScreen, m.loadGit())
		}
		return tea.Sequence(tea.ClearScreen, func() tea.Msg {
			m.emit(renderWelcome(m.ctx, m.app) + "\n  └─ " + theme.Styles.Fur.Render("started a new conversation"))
			return nil
		})
	case "/auth", "/provider", "/model":
		return m.runSettings(strings.TrimPrefix(name, "/"), strings.TrimSpace(rest))
	case "/permissions":
		if strings.TrimSpace(rest) == "reset" {
			m.perm.mode, m.perm.allowed = modeAsk, map[string]bool{}
		}
		m.emit(m.renderPermissions())
	case "/commit", "/push", "/pull":
		return m.begin(func(ctx context.Context) (<-chan assistant.Event, error) {
			return m.app.GitTurn(ctx, name, strings.TrimSpace(rest))
		})
	case "/readme":
		return m.begin(func(ctx context.Context) (<-chan assistant.Event, error) {
			return m.app.Assistant.Stream(ctx, assistant.ChatInput{
				RepoRoot: m.app.Cfg.RepoRoot,
				Message:  readmeMessage(rest),
				Files:    append([]string(nil), m.app.Files...),
			})
		})
	default:
		m.emit("  └─ " + errorLine(fmt.Sprintf("unknown command %s", name)))
	}
	return nil
}

// runSettings hands the terminal to the matching subcommand, so choosing a
// provider looks the same inside and outside the chat and keys never enter it.
func (m *model) runSettings(name, value string) tea.Cmd {
	binary, err := os.Executable()
	if err != nil {
		m.emit("  └─ " + errorLine(err.Error()))
		return nil
	}
	args := []string{name, "--config", m.app.Cfg.ConfigFile}
	if value != "" && name != "auth" {
		args = append(args, "--", value)
	}
	m.turn.away = true                                                              // hide the input box while the subcommand owns the terminal
	run := tea.ExecProcess(exec.Command(binary, args...), func(err error) tea.Msg { //nolint:gosec // re-runs this binary
		return settingsMsg{err}
	})

	// Let the renderer print the command and clear the box first.
	settle := func() tea.Msg { time.Sleep(80 * time.Millisecond); return nil }
	return tea.Sequence(settle, run)
}

// Mentions returns the known files named as @path.
func (m *model) Mentions(text string) []string {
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

// runTUI runs the interactive session.
func runTUI(ctx context.Context, application *app.App, options ...tea.ProgramOption) error {
	layout, warn := resolveLayout(application.Cfg.UI.Layout, isTerminal(), termWidth())
	if warn {
		fmt.Fprintln(os.Stderr, theme.Styles.Fur.Render("split layout needs a terminal; using inline"))
	}
	out := make(chan string, 4096)
	m := newModel(ctx, application, func(text string) { out <- text })
	m.split.enabled = layout == layoutSplit
	m.resize()
	welcome := renderWelcome(ctx, application)

	current, ok, err := application.Sessions.Lookup(ctx, application.Cfg.RepoRoot)
	if err != nil {
		return err
	}
	if ok {
		messages, historyErr := application.Sessions.History(ctx, current.ID)
		if historyErr != nil {
			return historyErr
		}
		for _, message := range messages {
			if message.Role == session.RoleUser {
				m.Remember(message.Content)
			}
		}
		if len(messages) > 0 {
			welcome += "\n  └─ " + theme.Styles.Fur.Render(fmt.Sprintf("resumed %d earlier messages · /clear to start fresh", len(messages)))
		}
	}
	if len(application.Files) > 0 {
		welcome += "\n  └─ " + theme.Styles.Fur.Render("context files: "+strings.Join(application.Files, ", "))
	}

	if m.split.enabled {
		options = append(options, tea.WithAltScreen(), tea.WithMouseCellMotion())
	}
	program := tea.NewProgram(m, options...)
	if !m.split.enabled {
		// One goroutine prints, so scrollback lines keep their order.
		go func() {
			for text := range out {
				program.Println(text)
			}
		}()
	}
	if m.split.enabled {
		m.emit(welcome)
	} else {
		m.print(welcome)
	}
	_, err = program.Run()
	if m.turn.cancel != nil {
		m.turn.cancel()
	}
	if m.split.enabled {
		printSplitExit(m)
	}
	return err
}

// printSplitExit leaves the last answer and a one-line summary in the normal
// scrollback after the alternate screen is gone.
func printSplitExit(m *model) {
	if strings.TrimSpace(m.split.lastRendered) != "" {
		fmt.Println(m.split.lastRendered)
	}
	total := m.turn.usage.InputTokens + m.turn.usage.OutputTokens
	fmt.Println(theme.Styles.Fur.Render(fmt.Sprintf("koala · %d turns · %s tok · session saved, resume with koala --continue", m.turn.turns, formatTokens(total))))
}
