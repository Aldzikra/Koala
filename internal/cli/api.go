package cli

import (
	"context"
	"encoding/json"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/tui"
	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/pkg/git"
)

// The aliases and accessors below keep the external tests in internal/cli/test
// working while they move into the packages that own the state.

// App bundles the long-lived dependencies of one CLI invocation.
type App = app.App

// Model is the interactive Bubble Tea model.
type Model = tui.Model

// Markdown renders streamed assistant text.
type Markdown = render.Markdown

// ConfirmRequest asks the UI to approve a tool call.
type ConfirmRequest = app.ConfirmRequest

// PermissionMode decides which tools run without asking.
type PermissionMode = tui.PermissionMode

// MenuItem is one completion candidate.
type MenuItem = tui.MenuItem

// Permission modes, from most careful to most permissive.
const (
	ModeAsk   = tui.ModeAsk
	ModeEdits = tui.ModeEdits
	ModePlan  = tui.ModePlan
	ModeAll   = tui.ModeAll
)

// DialogGuard is how long a permission dialog ignores keys typed just before
// it appeared.
const DialogGuard = tui.DialogGuard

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
	return tui.Run(ctx, application, tui.Options{}, options...)
}

// NewModel builds a TUI model.
func NewModel(ctx context.Context, application *App, print func(string)) *Model {
	return tui.NewModel(ctx, application, print)
}

// NewMarkdown builds a renderer for the given terminal width.
func NewMarkdown(width int) *Markdown { return render.NewMarkdown(width) }

// NewConfirmRequest builds a permission request for the UI channel.
func NewConfirmRequest(tool string, args json.RawMessage, reply chan bool) ConfirmRequest {
	return tui.NewConfirmRequest(tool, args, reply)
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

// StatusPicker chooses the rotating status phrase.
type StatusPicker = tui.StatusPicker

// StatusPhase is one kind of work shown in the status line.
type StatusPhase = tui.StatusPhase

// Status phases.
const (
	PhaseThinking  = tui.PhaseThinking
	PhaseReading   = tui.PhaseReading
	PhaseWriting   = tui.PhaseWriting
	PhaseGitRead   = tui.PhaseGitRead
	PhaseGitWrite  = tui.PhaseGitWrite
	PhaseGitRemote = tui.PhaseGitRemote
	PhaseConflict  = tui.PhaseConflict
	PhaseReadme    = tui.PhaseReadme
	PhaseWaiting   = tui.PhaseWaiting
	PhaseStopping  = tui.PhaseStopping
)

// NewStatusPicker builds a phrase picker for en, id, or mix.
func NewStatusPicker(lang string, seed int64) *StatusPicker {
	return tui.NewStatusPicker(lang, seed)
}

// PhaseForTool maps a tool name and its arguments to a status phase.
func PhaseForTool(name string, args json.RawMessage) StatusPhase {
	return tui.PhaseForTool(name, args)
}

// StatusPhrases returns every phrase for a language, for tests.
func StatusPhrases(lang string, patience bool) []string {
	return tui.StatusPhrases(lang, patience)
}

// SidebarState is the mutable sidebar state.
type SidebarState = tui.SidebarState

// PlanItem is one sidebar plan line.
type PlanItem = tui.PlanItem

// PlanState is the state of a plan line.
type PlanState = tui.PlanState

// Plan states.
const (
	PlanTodo   = tui.PlanTodo
	PlanNow    = tui.PlanNow
	PlanDone   = tui.PlanDone
	PlanFailed = tui.PlanFailed
)

// RenderSidebarForTest renders the sidebar from a plain git snapshot.
func RenderSidebarForTest(state SidebarState, snap git.StatusSnapshot, tokens, width, height int) string {
	return tui.RenderSidebarForTest(state, snap, tokens, width, height)
}

// ResolveLayout is the public form of resolveLayout for tests.
func ResolveLayout(mode string, tty bool, width int) (string, bool) {
	return tui.ResolveLayout(mode, tty, width)
}

// SplitViewportSize returns the conversation viewport size for a terminal.
func SplitViewportSize(totalWidth, totalHeight, inputHeight, footerHeight int, sidebar bool) (int, int) {
	return tui.SplitViewportSize(totalWidth, totalHeight, inputHeight, footerHeight, sidebar)
}
