package cli

import (
	"context"
	"encoding/json"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/internal/config"
)

// The aliases and accessors below are the public surface of the CLI package.
// They exist so the integration tests can live in internal/cli/test while the
// implementation stays unexported.

// App bundles the long-lived dependencies of one CLI invocation.
type App = app

// Model is the interactive Bubble Tea model.
type Model = model

// Markdown renders streamed assistant text.
type Markdown = markdown

// ConfirmRequest asks the UI to approve a tool call.
type ConfirmRequest = confirmRequest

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
	return buildApp(ctx, cfg)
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
func NewMarkdown(width int) *Markdown { return &markdown{width: width} }

// NewConfirmRequest builds a permission request for the UI channel.
func NewConfirmRequest(tool string, args json.RawMessage, reply chan bool) ConfirmRequest {
	return confirmRequest{tool: tool, args: args, reply: reply}
}

// Sanitize drops escape sequences and control characters from untrusted text.
func Sanitize(text string) string { return sanitize(text) }

// ConfirmLines lists every tool argument for a permission preview.
func ConfirmLines(name string, raw json.RawMessage) []string { return confirmLines(name, raw) }

// LineDiff renders the changed region between two texts.
func LineDiff(before, after string) []string { return lineDiff(before, after) }

// Working reports whether a turn is running.
func (m *model) Working() bool { return m.cancel != nil }

// Input returns the text area, for reading the current draft.
func (m *model) Input() *textarea.Model { return &m.input }

// Menu returns the completion candidates.
func (m *model) Menu() []MenuItem { return m.menu }

// Files returns the known repository files used for @mentions.
func (m *model) Files() []string { return m.files }

// SetFiles replaces the known repository files.
func (m *model) SetFiles(files []string) { m.files = files }

// SetCancel marks the model as working on a turn.
func (m *model) SetCancel(cancel context.CancelFunc) { m.cancel = cancel }

// DialogOpen reports whether a permission dialog is showing.
func (m *model) DialogOpen() bool { return m.dialog != nil }

// SetDialogOpened overrides when the current dialog appeared.
func (m *model) SetDialogOpened(opened time.Time) {
	if m.dialog != nil {
		m.dialog.opened = opened
	}
}

// Interrupted reports whether the current turn was stopped.
func (m *model) Interrupted() bool { return m.interrupted }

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
func (m *model) Mode() PermissionMode { return m.mode }
