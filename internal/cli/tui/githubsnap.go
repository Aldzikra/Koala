package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/pkg/gh"
)

// checkSnapshot is one PR check reduced to what the sidebar shows.
type checkSnapshot struct {
	Name       string
	Status     string
	Conclusion string
}

// githubSnapshot is the pull request state drawn in the sidebar. It is filled
// off the UI goroutine so View never runs gh.
type githubSnapshot struct {
	available bool
	number    int
	state     string
	draft     bool
	base      string
	review    string
	checks    []checkSnapshot
	pending   bool
	// reviews counts review requests when this is not the user's own PR.
	reviews int
}

// loadGitHub refreshes the pull request shown in the sidebar.
func (m *model) loadGitHub() tea.Cmd {
	client := m.app.GitHub
	return func() tea.Msg {
		if client == nil {
			return githubSnapshotMsg{}
		}
		ctx, cancel := context.WithTimeout(m.ctx, 15*time.Second)
		defer cancel()
		pr, err := client.PRView(ctx, "")
		if err != nil {
			if errors.Is(err, gh.ErrNotFound) {
				return githubSnapshotMsg{snapshot: githubSnapshot{available: true, reviews: reviewsRequested(m.ctx, client, 0)}}
			}
			return githubSnapshotMsg{}
		}
		snapshot := githubSnapshot{
			available: true,
			number:    pr.Number,
			state:     pr.State,
			draft:     pr.IsDraft,
			base:      pr.BaseRefName,
			review:    pr.ReviewDecision,
		}
		for _, check := range pr.Checks {
			snapshot.checks = append(snapshot.checks, checkSnapshot{
				Name: check.Name, Status: check.Status, Conclusion: check.Conclusion,
			})
		}
		snapshot.reviews = reviewsRequested(m.ctx, client, pr.Number)
		snapshot.pending = githubChecksRunning(snapshot.checks)
		return githubSnapshotMsg{snapshot: snapshot}
	}
}

// pollGitHub schedules the next check refresh, respecting github.poll_checks.
func (m *model) pollGitHub() tea.Cmd {
	interval := 60 * time.Second
	if m.app.Cfg != nil && m.app.Cfg.GitHub.PollChecks > 0 {
		interval = m.app.Cfg.GitHub.PollChecks
	}
	return tea.Tick(interval, func(time.Time) tea.Msg { return githubPollMsg{} })
}

// wantsGitHubPoll reports whether a refresh should schedule another one.
func (m *model) wantsGitHubPoll(snapshot githubSnapshot) bool {
	if !snapshot.available || !snapshot.pending || m.app.GitHub == nil || m.githubPolling {
		return false
	}
	m.githubPolling = true
	return true
}

func githubChecksRunning(checks []checkSnapshot) bool {
	for _, check := range checks {
		if checkState(check) == checkRunning {
			return true
		}
	}
	return false
}

type checkStateKind int

const (
	checkOK checkStateKind = iota
	checkFailed
	checkRunning
	checkSkipped
)

func checkState(check checkSnapshot) checkStateKind {
	switch strings.ToUpper(check.Conclusion) {
	case "SUCCESS", "NEUTRAL", "PASS":
		return checkOK
	case "FAILURE", "FAIL", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE":
		return checkFailed
	case "SKIPPED":
		return checkSkipped
	}
	switch strings.ToUpper(check.Status) {
	case "COMPLETED":
		return checkOK
	case "IN_PROGRESS", "QUEUED", "PENDING", "WAITING", "REQUESTED", "":
		return checkRunning
	}
	return checkRunning
}

func githubCheckCounts(checks []checkSnapshot) (ok, failed, running, skipped int) {
	for _, check := range checks {
		switch checkState(check) {
		case checkOK:
			ok++
		case checkFailed:
			failed++
		case checkSkipped:
			skipped++
		default:
			running++
		}
	}
	return ok, failed, running, skipped
}
