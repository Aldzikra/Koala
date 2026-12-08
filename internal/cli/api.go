package cli

import (
	"context"
	"encoding/json"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/pkg/git"
)

// The aliases and accessors below are the public surface of the CLI package.
// They exist so the integration tests can live in internal/cli/test while the
// implementation stays unexported.

// App bundles the long-lived dependencies of one CLI invocation.
type App = app.App

// Model is the interactive Bubble Tea model.
type Model = model

// Markdown renders streamed assistant text.
type Markdown = render.Markdown

// ConfirmRequest asks the UI to approve a tool call.
type ConfirmRequest = app.ConfirmRequest

// PermissionMode decides which tools run without asking.
type PermissionMode = permissionMode

// MenuItem is one completion candidate.
type MenuItem = menuItem

// Permission modes, from most careful to most permissive.
const (
	ModeAsk   = modeAsk
	ModeEdits = modeEdits
	ModePlan  = modePlan
	ModeAll   = modeAll
)

// DialogGuard is how long a permission dialog ignores keys typed just before
// it appeared.
const DialogGuard = dialogGuard

// Execute runs the koala command line.
func Execute() error { return newRootCmd().Execute() }

// PrintError writes a redacted error to stderr.
func PrintError(message string) { printError(message) }

// BuildApp wires the CLI services from cfg.
func BuildApp(ctx context.Context, cfg *config.Config) (*App, error) {
	return app.Build(ctx, cfg)
}

// RunTUI runs the interactive session.
func RunTUI(ctx context.Context, application *App, options ...tea.ProgramOption) error {
	return runTUI(ctx, application, options...)
}

// NewModel builds a TUI model.
func NewModel(ctx context.Context, application *App, print func(string)) *Model {
	return newModel(ctx, application, print)
}

// NewMarkdown builds a renderer for the given terminal width.
func NewMarkdown(width int) *Markdown { return render.NewMarkdown(width) }

// NewConfirmRequest builds a permission request for the UI channel.
func NewConfirmRequest(tool string, args json.RawMessage, reply chan bool) ConfirmRequest {
	return app.ConfirmRequest{Tool: tool, Args: args, Reply: reply}
}

// Sanitize drops escape sequences and control characters from untrusted text.
func Sanitize(text string) string { return render.Sanitize(text) }

// ConfirmLines lists every tool argument for a permission preview.
func ConfirmLines(name string, raw json.RawMessage) []string { return render.ConfirmLines(name, raw) }

// LineDiff renders the changed region between two texts.
func LineDiff(before, after string) []string { return render.LineDiff(before, after) }

// FormatToolOutput colours one tool's output line by line.
func FormatToolOutput(tool string, args json.RawMessage, text string) []string {
	return render.FormatToolOutput(tool, args, text)
}

// RenderToolCall renders the call line for a tool.
func RenderToolCall(name string, args json.RawMessage, width int) string {
	return render.ToolCall(name, args, width)
}

// RenderToolResult renders the preview lines for a tool result.
func RenderToolResult(tool string, args json.RawMessage, text string, failed bool, width int) string {
	return render.ToolResult(tool, args, text, failed, width)
}

// Working reports whether a turn is running.
func (m *model) Working() bool { return m.turn.cancel != nil }

// Input returns the text area, for reading the current draft.
func (m *model) Input() *textarea.Model { return &m.input }

// Menu returns the completion candidates.
func (m *model) Menu() []MenuItem { return m.menu.items }

// Files returns the known repository files used for @mentions.
func (m *model) Files() []string { return m.menu.files }

// SetFiles replaces the known repository files.
func (m *model) SetFiles(files []string) { m.menu.files = files }

// SetCancel marks the model as working on a turn.
func (m *model) SetCancel(cancel context.CancelFunc) { m.turn.cancel = cancel }

// DialogOpen reports whether a permission dialog is showing.
func (m *model) DialogOpen() bool { return m.dialog != nil }

// SetDialogOpened overrides when the current dialog appeared.
func (m *model) SetDialogOpened(opened time.Time) {
	if m.dialog != nil {
		m.dialog.opened = opened
	}
}

// Interrupted reports whether the current turn was stopped.
func (m *model) Interrupted() bool { return m.turn.interrupted }

// StatusPicker chooses the rotating status phrase.
type StatusPicker = statusPicker

// StatusPhase is one kind of work shown in the status line.
type StatusPhase = phase

// Status phases.
const (
	PhaseThinking  = phaseThinking
	PhaseReading   = phaseReading
	PhaseWriting   = phaseWriting
	PhaseGitRead   = phaseGitRead
	PhaseGitWrite  = phaseGitWrite
	PhaseGitRemote = phaseGitRemote
	PhaseConflict  = phaseConflict
	PhaseReadme    = phaseReadme
	PhaseWaiting   = phaseWaiting
	PhaseStopping  = phaseStopping
)

// NewStatusPicker builds a phrase picker for en, id, or mix.
func NewStatusPicker(lang string, seed int64) *StatusPicker {
	return newStatusPicker(lang, seed)
}

// PhaseForTool maps a tool name and its arguments to a status phase.
func PhaseForTool(name string, args json.RawMessage) StatusPhase {
	return phaseForTool(name, args)
}

// Phase returns the phase currently showing.
func (s *statusPicker) Phase() StatusPhase { return s.phase }

// StatusPhrases returns every phrase for a language, for tests.
func StatusPhrases(lang string, patience bool) []string {
	return languagePhrases(lang, patience)
}

// Mode returns the current permission mode.
func (m *model) Mode() PermissionMode { return m.perm.mode }

// SidebarState is the mutable sidebar state.
type SidebarState = sidebarState

// PlanItem is one sidebar plan line.
type PlanItem = planItem

// PlanState is the state of a plan line.
type PlanState = planState

// Plan states.
const (
	PlanTodo   = planTodo
	PlanNow    = planNow
	PlanDone   = planDone
	PlanFailed = planFailed
)

// RenderSidebarForTest renders the sidebar from a plain git snapshot.
func RenderSidebarForTest(state SidebarState, snap git.StatusSnapshot, tokens, width, height int) string {
	files := make([]fileState, 0, len(snap.Files))
	for _, file := range snap.Files {
		files = append(files, fileState{Path: file.Path, Index: file.Index, Work: file.Work})
	}
	return renderSidebar(state, gitSnapshot{
		isRepo:    true,
		branch:    snap.Branch,
		upstream:  snap.Upstream,
		base:      snap.Base,
		ahead:     snap.Ahead,
		behind:    snap.Behind,
		staged:    snap.Staged,
		modified:  snap.Modified,
		deleted:   snap.Deleted,
		noCommits: snap.NoCommits,
		files:     files,
	}, assistant.Usage{InputTokens: tokens}, width, height)
}

// SetSplit selects the split or inline layout.
func (m *model) SetSplit(split bool) {
	m.split.enabled = split
	if split {
		m.syncViewport()
	}
}

// Split reports whether the model renders the split layout.
func (m *model) Split() bool { return m.split.enabled }

// Emit adds one block of rendered text to the transcript.
func (m *model) Emit(text string) { m.emit(text) }

// HandleEvent feeds one assistant event to the model.
func (m *model) HandleEvent(event assistant.Event) tea.Cmd { return m.handleEvent(event) }

// SetNow injects the render clock so snapshots do not depend on wall time.
func (m *model) SetNow(now func() time.Time) { m.now = now }

// SetStarted overrides when the current turn began.
func (m *model) SetStarted(started time.Time) { m.turn.started = started }

// SetStatusPicker replaces the status phrase picker, so tests can fix its
// seed and phase.
func (m *model) SetStatusPicker(picker *statusPicker) { m.turn.status = picker }

// EmitUser adds one user message to the transcript or inline scrollback.
func (m *model) EmitUser(text string) { m.emitUser(text) }

// EmitAssistant adds a finished assistant answer. Inline mode renders it
// through the same Markdown path as a streamed turn.
func (m *model) EmitAssistant(text string) {
	if m.split.enabled {
		m.addBlock(transcriptBlock{kind: blockAssistant, raw: text})
		return
	}
	md := render.NewMarkdown(m.width)
	m.printText(md.Write(text) + md.Flush())
}

// EmitToolCall adds a tool call to the transcript or inline scrollback.
func (m *model) EmitToolCall(tool string, args json.RawMessage) { m.emitToolCall(tool, args) }

// EmitToolResult adds a tool result to the transcript or inline scrollback.
func (m *model) EmitToolResult(tool string, args json.RawMessage, text string, failed bool) {
	m.emitToolResult(tool, args, text, failed)
}

// Plan returns the current sidebar plan.
func (m *model) Plan() []PlanItem { return m.split.side.plan }

// SetPlan replaces the sidebar plan.
func (m *model) SetPlan(items []PlanItem) { m.split.side.plan = items }

// ScrollPage scrolls the split viewport by one page.
func (m *model) ScrollPage(direction int) { m.scrollPage(direction) }

// ScrollEnd jumps to the newest line and resumes auto-scroll.
func (m *model) ScrollEnd() { m.scrollEnd() }

// AutoScroll reports whether new output is followed automatically.
func (m *model) AutoScroll() bool { return m.split.autoScroll }

// SidebarShown reports whether the sidebar is visible at the current width.
func (m *model) SidebarShown() bool { return m.sidebarVisible() }

// ViewportWidth returns the current conversation viewport width.
func (m *model) ViewportWidth() int { return m.split.viewport.Width }

// ViewportHeight returns the current conversation viewport height.
func (m *model) ViewportHeight() int { return m.split.viewport.Height }

// Transcript returns the rendered transcript at the current width.
func (m *model) Transcript() []string { return m.transcriptLines(m.split.viewport.Width) }

// LastRendered returns the last assistant answer as it was rendered.
func (m *model) LastRendered() string { return m.split.lastRendered }
