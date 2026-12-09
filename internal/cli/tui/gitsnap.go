package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/pkg/git"
)

// fileState is one path shown in the sidebar.
type fileState struct {
	Path  string
	Index string
	Work  string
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
	noCommits bool
	backups   int
	files     []fileState
}

// loadGit refreshes the status bar snapshot without blocking View.
func (m *model) loadGit() tea.Cmd {
	root := m.app.RepoRoot
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 2*time.Second)
		defer cancel()
		snapshot, err := git.New(root).StatusSnapshot(ctx)
		if err != nil {
			return gitSnapshotMsg{}
		}
		backups, _ := git.New(root).ListBackups(ctx)
		files := make([]fileState, 0, len(snapshot.Files))
		for _, file := range snapshot.Files {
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
			noCommits: snapshot.NoCommits,
			backups:   len(backups),
			files:     files,
		}}
	}
}
