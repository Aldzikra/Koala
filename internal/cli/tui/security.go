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

// auditThrottle spaces the background audits and remembers whether the shown
// findings are still trustworthy.
type auditThrottle struct {
	last        time.Time
	lastSuccess time.Time
	scheduled   bool
	stale       bool
	// stamp fingerprints the ignore files that can change a result.
	stamp string
}

// loadSecurity runs a quick audit, without history, off the UI goroutine.
func (m *model) loadSecurity() tea.Cmd {
	if m.app.Repo == nil {
		return nil
	}
	m.audit.last = m.currentTime()
	at := m.audit.last
	root, repo, allow := m.app.RepoRoot, m.app.Repo, m.app.Cfg.Security.AllowPaths
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 20*time.Second)
		defer cancel()
		findings, err := toolpkg.SecurityAudit(ctx, root, repo, gitsec.Options{AllowPaths: allow})
		if err != nil {
			return securityMsg{err: err}
		}
		return securityMsg{findings: gitsec.Actionable(findings), at: at}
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

func sidebarSecurity(add func(string), blank func(), s sidebarState, width int, now time.Time) {
	if len(s.security) == 0 && !s.audit.stale {
		return
	}
	blank()
	add(theme.Styles.DiffDel.Render("SECURITY"))
	for _, f := range s.security[:min(len(s.security), sidebarMaxFindings)] {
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
	if s.audit.stale {
		hint := "last checked " + securityAge(s.audit.lastSuccess, now) + " · /security to recheck"
		for _, line := range strings.Split(ansi.Wrap(hint, max(width, 10), " "), "\n") {
			add(theme.Styles.Fur.Render(line))
		}
		return
	}
	add(theme.Styles.Fur.Render("/security to fix"))
}

// securityAge renders how old the last good audit is.
func securityAge(last, now time.Time) string {
	if last.IsZero() {
		return "never"
	}
	elapsed := now.Sub(last)
	if elapsed < 0 {
		return "just now"
	}
	switch {
	case elapsed < time.Minute:
		return "just now"
	case elapsed < time.Hour:
		return itoa(int(elapsed.Minutes())) + "m ago"
	case elapsed < 24*time.Hour:
		return itoa(int(elapsed.Hours())) + "h ago"
	default:
		return itoa(int(elapsed.Hours()/24)) + "d ago"
	}
}

func securitySegment(count int) barSegment {
	text := "! " + itoa(count)
	return barSegment{plain: text, styled: theme.Styles.NoseBar.Bold(true).Foreground(theme.Tool.Sec).Render(text)}
}
