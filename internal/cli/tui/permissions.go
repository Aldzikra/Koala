package tui

import (
	"sort"
	"strings"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	toolpkg "github.com/aldzikra/koala/internal/tool"
)

// permissionMode decides which tools run without asking. It lasts for this
// process only, so a new session always starts by asking.
type permissionMode int

const (
	modeAsk permissionMode = iota
	modeEdits
	modePlan
	modeAll
)

// permissions holds the process-wide answer policy for tool calls.
type permissions struct {
	mode    permissionMode
	allowed map[string]bool // tools allowed for the rest of this process
}

// autoAnswer reports whether a tool can be answered without asking.
func (m *model) autoAnswer(req app.ConfirmRequest) (allow, decided bool) {
	switch {
	case m.turn.interrupted:
		return false, true
	case m.perm.mode == modePlan:
		// Read-only actions never ask in the first place. If a tool is
		// argument-dependent, honour its read-only verdict explicitly.
		if m.app.Tools != nil {
			if t, ok := m.app.Tools.Get(req.Tool); ok && !toolpkg.NeedsConfirmation(t, req.Args) {
				return true, true
			}
		}
		return false, true
	case m.explicitApproval(req):
		// Merge, rerun, and comment always get a fresh dialog, even after
		// "allow all" or "always for this tool".
		return false, false
	case m.perm.mode == modeAll, m.perm.allowed[req.Tool], m.perm.mode == modeEdits && req.Tool == "write_file":
		return true, true
	}
	return false, false
}

// explicitApproval forwards the tool's own explicit-approval policy.
func (m *model) explicitApproval(req app.ConfirmRequest) bool {
	if m.app.Tools == nil {
		return false
	}
	t, ok := m.app.Tools.Get(req.Tool)
	return ok && toolpkg.RequiresExplicitApproval(t, req.Args)
}

func (m *model) cycleMode() {
	if m.perm.mode >= modePlan {
		m.perm.mode = modeAsk
		return
	}
	m.perm.mode++
}

func (m *model) renderPermissions() string {
	name := map[permissionMode]string{
		modeAsk: "ask before changes", modeEdits: "accept edits", modePlan: "plan (read-only)", modeAll: "allow all",
	}[m.perm.mode]
	var tools []string
	for tool := range m.perm.allowed {
		tools = append(tools, render.ToolTitle(tool))
	}
	sort.Strings(tools)
	list := strings.Join(tools, ", ")
	if list == "" {
		list = "none"
	}
	return "  └─ mode: " + name + "\n     always allowed: " + list +
		"\n     " + theme.Styles.Fur.Render("lasts until you exit · /permissions reset to ask again")
}
