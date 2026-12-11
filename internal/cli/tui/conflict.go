// conflict.go draws an unfinished merge or rebase and drives /resolve.
package tui

import (
	"context"
	"encoding/json"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/pkg/git"
)

type conflictEntry struct {
	path   string
	blocks int
}

// conflictState is the operation with files still in conflict. The zero value
// means there is none.
type conflictState struct {
	kind             git.OperationKind
	branch, source   string
	theirs, progress string
	files            []conflictEntry
}

// loadConflicts reads the conflicts, if any. It runs off the UI goroutine.
func loadConflicts(ctx context.Context, client *git.Client) conflictState {
	paths, err := client.ConflictFiles(ctx)
	if err != nil || len(paths) == 0 {
		return conflictState{}
	}
	op, err := client.OperationState(ctx)
	if err != nil {
		return conflictState{}
	}
	state := conflictState{
		kind: op.Kind, branch: op.Branch, source: op.Source,
		theirs: op.Theirs, progress: op.Progress(),
	}
	for _, path := range paths {
		blocks, _ := client.ConflictBlocks(ctx, path)
		state.files = append(state.files, conflictEntry{path: path, blocks: blocks})
	}
	return state
}

func (c conflictState) title() string {
	commit := c.theirs[:min(len(c.theirs), 7)]
	switch c.kind {
	case git.OpMerge:
		return "merging " + c.source + " into " + c.branch
	case git.OpRebase:
		return strings.TrimSpace("rebasing " + c.progress)
	case git.OpCherryPick:
		return "cherry-picking " + commit
	case git.OpRevert:
		return "reverting " + commit
	}
	return "unresolved files"
}

// segment is the status bar form, such as "rebase 3/7 2!".
func (c conflictState) segment() string {
	name := string(c.kind)
	if name == "" {
		name = "conflict"
	}
	if c.progress != "" {
		name += " " + c.progress
	}
	return name + " " + itoa(len(c.files)) + "!"
}

func sidebarConflict(add func(string), blank func(), c conflictState) {
	if len(c.files) == 0 {
		return
	}
	blank()
	add(theme.Styles.Ember.Bold(true).Render("CONFLICT"))
	add(theme.Styles.Bold.Render(render.Sanitize(c.title())))
	for i, file := range c.files {
		if i == sidebarMaxFiles {
			add(theme.Styles.Fur.Render("+" + itoa(len(c.files)-i) + " more"))
			break
		}
		line := "! " + render.Sanitize(file.path)
		if file.blocks > 0 {
			line += theme.Styles.Fur.Render(" · " + itoa(file.blocks))
		}
		add(theme.Styles.Honey.Render(line))
	}
	add(theme.Styles.Fur.Render("/resolve to start"))
}

// startResolve plans one step per conflicted file and asks the model.
func (m *model) startResolve(rest string) tea.Cmd {
	if len(m.git.conflict.files) > 0 {
		for _, file := range m.git.conflict.files {
			m.setPlan("resolve "+render.Sanitize(file.path), planTodo)
		}
		m.setPlan("run checks", planTodo)
		m.setPlan("continue", planTodo)
	}
	return m.ask(resolveMessage(rest))
}

func resolveMessage(path string) string {
	scope := "every conflicted file"
	if path = strings.TrimSpace(path); path != "" {
		scope = path
	}
	return "Resolve the conflicts in " + scope + ". Call conflict_resolve action=status first. If blocks are auto-resolvable, call action=auto. Then for each file: action=context, action=propose, action=apply. When none are left, call action=continue."
}

// finishResolved ticks the files that are no longer in conflict.
func (m *model) finishResolved(c conflictState) {
	open := make(map[string]bool, len(c.files))
	for _, file := range c.files {
		open["resolve "+render.Sanitize(file.path)] = true
	}
	for i, item := range m.split.side.plan {
		if strings.HasPrefix(item.Text, "resolve ") && !open[item.Text] {
			m.split.side.plan[i].State = planDone
		}
	}
}

func (m *model) planConflict(tool string, args json.RawMessage) {
	if tool != conflictTool {
		return
	}
	switch render.ReviewAction(args) {
	case "context":
		var in struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(args, &in)
		m.setPlan("resolve "+render.Sanitize(in.Path), planNow)
	case "continue":
		m.setPlan("run checks", planNow)
		m.setPlan("continue", planNow)
	}
}

func (m *model) planConflictResult(tool, action string, failed bool) {
	if tool == conflictTool && action == "continue" {
		m.setState("run checks", resultState(failed))
		m.setState("continue", resultState(failed))
	}
}
