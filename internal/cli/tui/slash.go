package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/cli/theme"
)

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
				Files:    append(append([]string(nil), m.app.Files...), m.mentions(text)...),
			})
		})
	}
	return m.runCommand(name, rest)
}

// runCommand dispatches one slash command.
func (m *model) runCommand(name, rest string) tea.Cmd {
	switch name {
	case "/copy":
		m.CopyAnswer()
	case "/exit", "/quit":
		return tea.Quit
	case "/help":
		m.emit(renderHelp())
	case "/clear":
		return m.clearConversation()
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

// clearConversation archives the session and starts from an empty transcript.
func (m *model) clearConversation() tea.Cmd {
	if _, err := m.app.Sessions.Clear(m.ctx, m.app.Cfg.RepoRoot); err != nil {
		m.emit(errorLine(err.Error()))
		return nil
	}
	m.turn.usage = assistant.Usage{}
	m.turn.lastOutput = ""
	if !m.split.enabled {
		return tea.Sequence(tea.ClearScreen, func() tea.Msg {
			m.emit(m.app.Welcome(m.ctx) + "\n  └─ " + theme.Styles.Fur.Render("started a new conversation"))
			return nil
		})
	}
	// The split view draws from the transcript, so a new conversation starts
	// from an empty one instead of appending below the old.
	m.split.transcript = nil
	m.split.side = sidebarState{}
	m.turn.inText = false
	m.split.lastRendered = ""
	m.turn.turns = 0
	m.split.autoScroll = true
	m.split.viewport.GotoTop()
	m.emit(m.app.Welcome(m.ctx) + "\n  └─ " + theme.Styles.Fur.Render("started a new conversation"))
	m.syncViewport()
	return tea.Batch(tea.ClearScreen, m.loadGit())
}

// runSettings hands the terminal to the injected settings flow, so choosing a
// provider looks the same inside and outside the chat and keys never enter it.
func (m *model) runSettings(name, value string) tea.Cmd {
	settings := m.opts.Settings
	if settings == nil {
		m.emit("  └─ " + errorLine("settings are not available"))
		return nil
	}
	cmd, err := settings(name, value)
	if err != nil {
		m.emit("  └─ " + errorLine(err.Error()))
		return nil
	}
	m.turn.away = true // hide the input box while the subcommand owns the terminal
	run := tea.ExecProcess(cmd, func(err error) tea.Msg {
		return settingsMsg{err: err}
	})

	// Let the renderer print the command and clear the box first.
	settle := func() tea.Msg { time.Sleep(80 * time.Millisecond); return nil }
	return tea.Sequence(settle, run)
}

// readmeMessage builds the agent prompt for the /readme slash command.
func readmeMessage(template string) string {
	template = strings.TrimSpace(template)
	if template == "" {
		template = "default"
	}
	return fmt.Sprintf("Generate a README.md for this repository: call readme_generate with mode=scan, then write it with mode=write following the template %s.", template)
}
