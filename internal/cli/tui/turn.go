package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
)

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
	m.turn.offerRoll, m.turn.inspectDone = false, false
	m.turn.turns++
	m.clearFinishedPlan()
	m.split.answerRaw.Reset()
	m.turn.inlineRaw.Reset()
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
		if m.turn.inspectDone {
			m.loadPlanFromAnswer(m.split.answerRaw.String())
			m.turn.inspectDone = false
		}
		m.endText()
		m.turn.toolCount++
		m.planCall(event.Tool, event.Args)
		if !m.turn.interrupted {
			m.turn.status.Set(phaseForTool(event.Tool, event.Args), time.Now())
		}
		m.emitToolCall(event.Tool, event.Args)
	case assistant.EventToolResult:
		return m.handleToolResult(event)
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

// handleToolResult records a finished tool call, refreshes any snapshot it may
// have invalidated, and waits for the next event.
func (m *model) handleToolResult(event assistant.Event) tea.Cmd {
	m.turn.lastOutput, m.turn.ranTool = event.Text, true
	m.planResult(event.Tool, event.Text, event.Failed)
	if token := rollbackToken(event.Text); token != "" {
		m.turn.rollback = token
	}
	if event.Tool == "run_checks" && strings.Contains(event.Text, "FAIL ") && m.turn.rollback != "" {
		m.turn.offerRoll = true
		m.emit(theme.Styles.Honey.Render("  └─ checks failed · [r] rollback  [f] let koala fix  [k] keep"))
	}
	if !m.turn.interrupted {
		m.turn.status.Set(phaseThinking, time.Now())
	}
	m.emitToolResult(event.Tool, event.Args, event.Text, event.Failed)
	var cmds []tea.Cmd
	if isGitTool(event.Tool) {
		cmds = append(cmds, m.loadGit())
	}
	if needsGitHubRefresh(event.Tool) {
		cmds = append(cmds, m.loadGitHub())
	}
	if event.Tool == "security_check" {
		// A scan, a .gitignore fix, and untrack all change what is shown.
		cmds = append(cmds, m.loadSecurity())
	}
	if len(cmds) == 0 {
		return m.wait()
	}
	return tea.Batch(append(cmds, m.wait())...)
}

// isGitTool reports whether a finished tool may have changed repository state.
func isGitTool(name string) bool {
	return name == "git_ops" || strings.HasPrefix(name, "git_")
}

// needsGitHubRefresh reports whether a finished tool may have changed the PR,
// its checks, or the repository it points at.
func needsGitHubRefresh(name string) bool {
	switch name {
	case "git_push", "git_fetch", "git_pull", "github_ops", "workflow_generate":
		return true
	}
	return false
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
	m.teardownTurn()
	draft := m.turn.pendingCmd
	m.turn.pendingCmd = ""

	m.emitTurnSummary(err, elapsed)

	switch {
	case m.turn.interrupted:
		m.resumeAfterInterrupt(draft)
	case err != nil:
		m.reportTurnError(err)
	case len(m.turn.queue) > 0:
		return tea.Batch(m.drainQueue()...)
	}
	return tea.Batch(m.loadFiles, m.loadGit())
}

func (m *model) teardownTurn() {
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
}

func (m *model) emitTurnSummary(err error, elapsed int) {
	if err != nil || m.turn.interrupted || !m.turn.ranTool || m.turn.toolCount == 0 {
		return
	}
	plural := "tools"
	if m.turn.toolCount == 1 {
		plural = "tool"
	}
	m.emit(theme.Styles.Fur.Render(fmt.Sprintf("└─ done in %ds · %d %s", elapsed, m.turn.toolCount, plural)))
}

func (m *model) resumeAfterInterrupt(draft string) {
	m.emit("  └─ " + theme.Styles.Ember.Render("Interrupted") + theme.Styles.Fur.Render(" · what should Koala do instead?"))
	draft = strings.TrimSpace(strings.Join(append(m.turn.queue, draft, m.input.Value()), "\n"))
	m.turn.queue = nil
	m.SetInput(draft)
}

func (m *model) reportTurnError(err error) {
	m.emit("  └─ " + errorLine(err.Error()))
	if m.turn.ranTool {
		m.emit("     " + theme.Styles.Fur.Render(`finished steps are kept; say "continue" to pick up from here`))
	}
	if len(m.turn.queue) > 0 {
		m.SetInput(strings.TrimSpace(strings.Join(append(m.turn.queue, m.input.Value()), "\n")))
		m.turn.queue = nil
	}
}

func (m *model) drainQueue() []tea.Cmd {
	var cmds []tea.Cmd
	for len(m.turn.queue) > 0 && !m.working() {
		next := m.turn.queue[0]
		m.turn.queue = m.turn.queue[1:]
		cmds = append(cmds, m.submit(next))
	}
	return cmds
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
