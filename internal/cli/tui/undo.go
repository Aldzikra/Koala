package tui

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldzikra/koala/internal/assistant"
)

// undoArgs maps /undo, /undo list, /undo <id> [revert] and /redo onto the
// undo tool.
func undoArgs(command, rest string) (json.RawMessage, error) {
	fields := strings.Fields(rest)
	args := map[string]any{"action": "undo", "last": true}
	switch {
	case command == "/redo" && len(fields) == 0:
		args = map[string]any{"action": "redo"}
	case command == "/redo":
		return nil, errors.New("usage: /redo")
	case len(fields) == 1 && fields[0] == "list":
		args = map[string]any{"action": "list"}
	case len(fields) > 0:
		if fields[len(fields)-1] == "revert" {
			args["revert"], fields = true, fields[:len(fields)-1]
		}
		if len(fields) == 0 {
			break
		}
		id, err := strconv.Atoi(strings.TrimPrefix(fields[0], "#"))
		if err != nil || id <= 0 || len(fields) > 1 {
			return nil, errors.New("usage: /undo [list | <id>] [revert]")
		}
		delete(args, "last")
		args["id"] = id
	}
	return json.Marshal(args)
}

// runJournalCommand handles /undo and /redo; anything else is unknown.
func (m *model) runJournalCommand(name, rest string) tea.Cmd {
	if name == "/resolve" {
		return m.startResolve(rest)
	}
	if name == "/undo" || name == "/redo" {
		return m.runUndo(name, rest)
	}
	m.emit("  └─ " + errorLine("unknown command "+name))
	return nil
}

// runUndo runs the undo tool as its own turn, so it shows the approval card
// without a model round trip.
func (m *model) runUndo(command, rest string) tea.Cmd {
	args, err := undoArgs(command, rest)
	if err != nil {
		m.emit("  └─ " + errorLine(err.Error()))
		return nil
	}
	return m.begin(func(ctx context.Context) (<-chan assistant.Event, error) {
		return m.app.ToolTurn(ctx, "undo", command, args), nil
	})
}
