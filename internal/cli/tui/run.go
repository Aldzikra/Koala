package tui

import (
	"context"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/internal/session"
)

// Run starts the interactive TUI session.
func Run(ctx context.Context, application *app.App, opts Options, options ...tea.ProgramOption) error {
	layout, warn := resolveLayout(application.Cfg.UI.Layout, app.IsTerminal(), app.TermWidth())
	if warn {
		fmt.Fprintln(os.Stderr, theme.Styles.Fur.Render("split layout needs a terminal; using inline"))
	}
	out := make(chan string, 4096)
	m := newModel(ctx, application, opts, func(text string) { out <- text })
	m.split.enabled = layout == layoutSplit
	m.resize()

	watchCtx, stopWatch := context.WithCancel(ctx)
	defer stopWatch()
	watch, err := application.WatchRepo(watchCtx)
	if err != nil {
		fmt.Fprintln(os.Stderr, theme.Styles.Fur.Render("watch: "+err.Error()))
	}
	m.watch = watch

	welcome, err := runWelcome(ctx, application, m)
	if err != nil {
		return err
	}
	welcome = contextFilesNotice(welcome, application.Files)

	options = append(options, tea.WithReportFocus())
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

func runWelcome(ctx context.Context, application *app.App, m *model) (string, error) {
	welcome := application.Welcome(ctx)
	current, ok, err := application.Sessions.Lookup(ctx, application.Cfg.RepoRoot)
	if err != nil {
		return "", err
	}
	if !ok {
		return welcome, nil
	}
	messages, err := application.Sessions.History(ctx, current.ID)
	if err != nil {
		return "", err
	}
	for _, message := range messages {
		if message.Role == session.RoleUser {
			m.Remember(message.Content)
		}
	}
	if len(messages) > 0 {
		welcome += "\n  └─ " + theme.Styles.Fur.Render(fmt.Sprintf("resumed %d earlier messages · /clear to start fresh", len(messages)))
	}
	return welcome, nil
}

func contextFilesNotice(welcome string, files []string) string {
	if len(files) == 0 {
		return welcome
	}
	return welcome + "\n  └─ " + theme.Styles.Fur.Render("context files: "+strings.Join(files, ", "))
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
