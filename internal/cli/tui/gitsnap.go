package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/pkg/git"
)

const statusHighlight = 2 * time.Second

// fileState is one path shown in the sidebar.
type fileState struct {
	Path      string
	Index     string
	Work      string
	ChangedAt time.Time
}

// gitSnapshot is the display state of the repository, refreshed off the UI
// goroutine so View never runs git.
type gitSnapshot struct {
	isRepo    bool
	branch    string
	upstream  string
	base      string
	ahead     int
	behind    int
	staged    int
	modified  int
	deleted   int
	untracked int
	noCommits bool
	undoable  int
	files     []fileState
	conflict  conflictState
}

// loadGit refreshes the status bar snapshot without blocking View. While one
// load is in flight further requests collapse into a single follow-up.
func (m *model) loadGit() tea.Cmd {
	if m.reload.inFlight {
		m.reload.queued = true
		return nil
	}
	m.reload.inFlight = true
	root, log := m.app.RepoRoot, m.app.Journal
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 2*time.Second)
		defer cancel()
		snapshot, err := git.New(root).StatusSnapshot(ctx)
		if err != nil {
			return gitSnapshotMsg{}
		}
		undoable := 0
		if log != nil {
			undoable, _ = log.CountUndoable(ctx, root)
		}
		files := make([]fileState, 0, len(snapshot.Files))
		untracked := 0
		for _, file := range snapshot.Files {
			if file.Index == "?" && file.Work == "?" {
				untracked++
			}
			files = append(files, fileState{Path: file.Path, Index: file.Index, Work: file.Work})
		}
		return gitSnapshotMsg{snapshot: gitSnapshot{
			isRepo:    true,
			branch:    snapshot.Branch,
			upstream:  snapshot.Upstream,
			base:      snapshot.Base,
			ahead:     snapshot.Ahead,
			behind:    snapshot.Behind,
			staged:    snapshot.Staged,
			modified:  snapshot.Modified,
			deleted:   snapshot.Deleted,
			untracked: untracked,
			noCommits: snapshot.NoCommits,
			undoable:  undoable,
			files:     files,
			conflict:  loadConflicts(ctx, git.New(root)),
		}}
	}
}

// applyGitSnapshot merges a finished load and reports whether any file status
// changed, which starts the two-second highlight window.
func (m *model) applyGitSnapshot(next gitSnapshot) bool {
	if !m.reload.loaded {
		m.reload.loaded = true
		m.git = next
		return false
	}
	previous := make(map[string]fileState, len(m.git.files))
	for _, file := range m.git.files {
		previous[file.Path] = file
	}
	now := m.currentTime()
	changed := false
	for i := range next.files {
		old, ok := previous[next.files[i].Path]
		if ok && old.Index == next.files[i].Index && old.Work == next.files[i].Work {
			next.files[i].ChangedAt = old.ChangedAt
			continue
		}
		next.files[i].ChangedAt = now
		changed = true
	}
	m.git = next
	return changed
}

// waitRepo waits for the next watcher signal and turns it into a message. A
// closed channel ends the loop by returning no message.
func waitRepo(watch <-chan struct{}) tea.Cmd {
	if watch == nil {
		return nil
	}
	return func() tea.Msg {
		if _, ok := <-watch; !ok {
			return nil
		}
		return repoChangedMsg{}
	}
}

func highlightTick() tea.Cmd {
	return tea.Tick(statusHighlight, func(time.Time) tea.Msg { return highlightMsg{} })
}
