package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	toolpkg "github.com/aldzikra/koala/internal/tool"
	"github.com/aldzikra/koala/pkg/gitsec"
)

const (
	auditInterval      = 10 * time.Second
	sidebarMaxFindings = 3
)

// auditThrottle spaces the background audits.
type auditThrottle struct {
	last      time.Time
	scheduled bool
}

// loadSecurity runs a quick audit, without history, off the UI goroutine.
func (m *model) loadSecurity() tea.Cmd {
	if m.app.Repo == nil {
		return nil
	}
	m.audit.last = m.currentTime()
	root, repo, allow := m.app.RepoRoot, m.app.Repo, m.app.Cfg.Security.AllowPaths
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 20*time.Second)
		defer cancel()
		findings, err := toolpkg.SecurityAudit(ctx, root, repo, gitsec.Options{AllowPaths: allow})
		if err != nil {
			return nil // not a repository, or git is busy: keep what is shown
		}
		return securityMsg{findings: gitsec.Actionable(findings)}
	}
}

// auditThrottled audits at most once per interval. A change inside the window
// schedules one trailing audit so it is not lost.
func (m *model) auditThrottled() tea.Cmd {
	if m.app.Repo == nil || m.audit.scheduled {
		return nil
	}
	wait := auditInterval - m.currentTime().Sub(m.audit.last)
	if wait <= 0 {
		return m.loadSecurity()
	}
	m.audit.scheduled = true
	return tea.Tick(wait, func(time.Time) tea.Msg { return securityDueMsg{} })
}

func sidebarSecurity(add func(string), findings []gitsec.Finding, width int) {
	if len(findings) == 0 {
		return
	}
	add(theme.Styles.DiffDel.Render("SECURITY"))
	for _, f := range findings[:min(len(findings), sidebarMaxFindings)] {
		// A long path wraps under the marker instead of losing its line number.
		wrapped := ansi.Wrap(render.Sanitize(f.Summary()), max(width-2, 10), "/")
		for i, part := range strings.Split(wrapped, "\n") {
			mark := "  "
			if i == 0 {
				mark = theme.Styles.DiffDel.Render("! ")
			}
			add(mark + theme.Styles.Text.Render(part))
		}
	}
	add(theme.Styles.Fur.Render("/security to fix"))
}

func securitySegment(count int) barSegment {
	text := "! " + itoa(count)
	return barSegment{plain: text, styled: theme.Styles.NoseBar.Bold(true).Foreground(theme.Tool.Sec).Render(text)}
}
