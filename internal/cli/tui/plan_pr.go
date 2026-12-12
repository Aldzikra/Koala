package tui

import (
	"encoding/json"
	"strings"

	"github.com/aldzikra/koala/internal/cli/render"
)

// pendingArgs carries the current tool arguments from beginAction to the plan.
// It is cleared when the call starts so unrelated tools never read stale JSON.
func (m *model) rememberPlanArgs(args json.RawMessage) {
	m.split.pendingArgs = append(m.split.pendingArgs[:0], args...)
}

func planArgString(args json.RawMessage, key string) string {
	if len(args) == 0 {
		return ""
	}
	var in map[string]json.RawMessage
	if err := json.Unmarshal(args, &in); err != nil {
		return ""
	}
	raw, ok := in[key]
	if !ok {
		return ""
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return ""
	}
	return strings.TrimSpace(value)
}

func planArgBool(args json.RawMessage, key string) bool {
	if len(args) == 0 {
		return false
	}
	var in map[string]json.RawMessage
	if err := json.Unmarshal(args, &in); err != nil {
		return false
	}
	raw, ok := in[key]
	if !ok {
		return false
	}
	var value bool
	return json.Unmarshal(raw, &value) == nil && value
}

// planBranch names the head of the pull request flow, preferring the tool
// arguments over the current branch.
func (m *model) planBranch(args json.RawMessage) string {
	branch := planArgString(args, "branch")
	if branch == "" {
		branch = planArgString(args, "head")
	}
	if branch == "" {
		branch = render.Sanitize(m.git.branch)
	}
	if branch == "" || branch == "(detached)" {
		return "branch"
	}
	return branch
}

// planBase names the target of a pull request: the tool's base, the open PR's
// base, or the repository default from the sidebar.
func (m *model) planBase(args json.RawMessage) string {
	branch := m.planBranch(args)
	for _, candidate := range []string{
		planArgString(args, "base"),
		m.split.side.github.base,
		render.Sanitize(m.git.base),
	} {
		candidate = render.Sanitize(strings.TrimSpace(candidate))
		if candidate != "" && candidate != branch {
			return candidate
		}
	}
	return "main"
}

// startPRPlan replaces a finished plan with the pull request sequence and is
// idempotent once that sequence is already on screen.
func (m *model) startPRPlan(base string) {
	if m.hasPRPlan() {
		m.setPRPlanBase(base)
		return
	}
	// The pull request flow replaces whatever plan was on screen, including a
	// finished refactor or split-commit plan from an earlier task.
	branch := m.planBranch(m.split.pendingArgs)
	m.split.side.plan = []planItem{
		{Text: "create branch", State: planTodo},
		{Text: "commit", State: planTodo},
		{Text: "push " + branch, State: planTodo},
		{Text: "open PR → " + base, State: planTodo},
	}
}

func (m *model) hasPRPlan() bool {
	for _, item := range m.split.side.plan {
		if strings.HasPrefix(item.Text, "open PR") {
			return true
		}
	}
	return false
}

func (m *model) setPRPlanBase(base string) {
	for i := range m.split.side.plan {
		if strings.HasPrefix(m.split.side.plan[i].Text, "open PR") {
			m.split.side.plan[i].Text = "open PR → " + base
			return
		}
	}
}

func (m *model) setPRPlanBranch(branch string) {
	for i := range m.split.side.plan {
		if strings.HasPrefix(m.split.side.plan[i].Text, "push ") {
			m.split.side.plan[i].Text = "push " + branch
			return
		}
	}
}
