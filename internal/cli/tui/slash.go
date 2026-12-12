package tui

import (
	"context"
	"fmt"
	"strconv"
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
	if cmd, handled := m.promptCommand(name, rest); handled {
		return cmd
	}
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
	default:
		return m.runJournalCommand(name, rest)
	}
	return nil
}

// promptCommand starts the slash commands that only send a prompt.
func (m *model) promptCommand(name, rest string) (tea.Cmd, bool) {
	switch name {
	case "/reset":
		return m.ask(resetMessage(rest)), true
	case "/readme":
		return m.ask(readmeMessage(rest)), true
	case "/refactor":
		return m.ask(refactorMessage(rest)), true
	case "/docs":
		return m.ask(docsMessage(rest)), true
	case "/cleanup":
		return m.ask(cleanupMessage(rest)), true
	case "/security":
		return tea.Batch(m.ask(securityMessage), m.loadSecurity()), true
	case "/pr", "/checks", "/ci", "/review":
		return m.ask(githubMessage(name, rest)), true
	}
	return nil, false
}

// ask starts a turn with a prompt built by a slash command.
func (m *model) ask(message string) tea.Cmd {
	return m.begin(func(ctx context.Context) (<-chan assistant.Event, error) {
		return m.app.Assistant.Stream(ctx, assistant.ChatInput{
			RepoRoot: m.app.Cfg.RepoRoot,
			Message:  message,
			Files:    append([]string(nil), m.app.Files...),
		})
	})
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

// securityMessage is the agent prompt for /security.
const securityMessage = "Call security_check with action=scan, history=true and history_limit=500. Report every finding by severity with its path, then offer the fix for each one (fix_gitignore or untrack) and wait for my choice. If a secret reached history or a remote, tell me to rotate it first. Never rewrite history."

// cleanupMessage builds the agent prompt for /cleanup [branch|--all].
func cleanupMessage(rest string) string {
	switch target := strings.TrimSpace(rest); target {
	case "--all":
		return "Call github_ops with action=branch_cleanup_all, then report which branches were deleted and which failed."
	case "":
		return "Call github_ops with action=branch_cleanup for the current branch and report what was deleted."
	default:
		return fmt.Sprintf("Call github_ops with action=branch_cleanup and branch=%q, then report what was deleted.", target)
	}
}

// resetMessage builds the agent prompt for /reset. Without a mode the model
// must ask instead of guessing, because the modes keep different things.
func resetMessage(rest string) string {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "The developer asked to reset this branch but did not name a mode. Explain in one line each: soft keeps changes staged, mixed keeps changes in the files (unstaged), hard discards commits AND uncommitted changes, and keep moves history but preserves local changes when safe. Ask which mode and which ref, then call git_ops with action=reset only after they answer. Never suggest hard unless they ask for it."
	}
	return fmt.Sprintf("Call git_ops with action=reset for %q. Show the approval card, state exactly what will be kept or discarded, and mention that /undo restores the backup. Use hard only when the developer explicitly asked to discard work.", rest)
}

// refactorMessage builds the agent prompt for /refactor.
func refactorMessage(rest string) string {
	scope := strings.TrimSpace(rest)
	target := "code_inspect without a path"
	if scope != "" {
		target = fmt.Sprintf("code_inspect with path=%q", scope)
	}
	return fmt.Sprintf("Refactor %s in small, verifiable steps. First call %s and summarize the findings. Then propose a numbered plan with one behavior-preserving change per step. Apply each step with edit_file or apply_changes, never by rewriting a whole file when a unique edit is enough. After every applied step call run_checks with which=test and which=lint when they are configured, and stop on failure to show the output. Do not change behavior unless I explicitly ask.", scopeLabel(scope), target)
}

// docsMessage builds the agent prompt for /docs.
func docsMessage(rest string) string {
	scope := strings.TrimSpace(rest)
	target := "docs_generate with mode=scan"
	if scope != "" {
		target = fmt.Sprintf("docs_generate with mode=scan and path=%q", scope)
	}
	return fmt.Sprintf("Document %s. Call %s, summarize the undocumented exported symbols and the relevant docs, then call docs_generate with mode=write. Only add or fix doc comments and .md files under docs/ or README; never change code, and use unique edit_file or apply_changes steps. After writing, call run_checks with which=lint when it is configured.", scopeLabel(scope), target)
}

func scopeLabel(scope string) string {
	if scope == "" {
		return "the whole repository"
	}
	return scope
}

// reviewMessage is the prompt of /review [number]. It must not itself read as
// a request to approve; pr_review checks the user's message for one.
func reviewMessage(rest string) string {
	return strings.TrimSpace(fmt.Sprintf("Review pull request %s: call pr_review action=prepare, then action=draft with your findings, then action=submit so I get the approval card. %s",
		reviewTarget(rest), reviewNote(rest)))
}

func reviewTarget(rest string) string {
	if first, _, _ := strings.Cut(rest, " "); isNumber(first) {
		return "number " + strings.TrimPrefix(first, "#")
	}
	return "of the current branch"
}

func reviewNote(rest string) string {
	if first, note, _ := strings.Cut(rest, " "); isNumber(first) {
		return strings.TrimSpace(note)
	}
	return rest
}

func isNumber(text string) bool {
	n, err := strconv.Atoi(strings.TrimPrefix(text, "#"))
	return err == nil && n > 0
}

// githubMessage builds the agent prompt for /pr, /checks, and /ci.
func githubMessage(command, rest string) string {
	rest = strings.TrimSpace(rest)
	switch command {
	case "/review":
		return reviewMessage(rest)
	case "/pr":
		if rest != "" {
			return fmt.Sprintf("Open or update the pull request for this branch with github_ops: %s. Call pr_status first, then pr_create once the title and body are clear. Do not merge it.", rest)
		}
		return "Show the pull request status for the current branch with github_ops pr_status. If there is no pull request, propose a concise title and body, then open it with github_ops pr_create and push the branch first when needed. Never merge without an explicit request."
	case "/checks":
		if rest != "" {
			return fmt.Sprintf("Call github_ops runs_list for %s, then call run_view on any failed run and summarize the failing job, the error, and a concrete fix.", rest)
		}
		return "Call github_ops runs_list for the current branch, then call run_view on any failed run. Summarize the failing job, the error, and a concrete fix."
	default:
		if rest != "" {
			return fmt.Sprintf("Call workflow_generate with mode=scan for %s, summarize the plan, then call it with mode=write. Do not overwrite an existing workflow without asking.", rest)
		}
		return "Call workflow_generate with mode=scan, summarize the planned workflow files and jobs, then call it with mode=write. Do not overwrite an existing workflow without asking."
	}
}
