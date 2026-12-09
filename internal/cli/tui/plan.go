package tui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/cli/render"
)

// --- plan ---------------------------------------------------------------

func (m *model) planCall(tool string, args json.RawMessage) {
	action := ""
	if tool == "git_ops" {
		action = render.GitOpsAction(args)
		m.split.pendingAction = action
	} else {
		m.split.pendingAction = ""
	}
	switch {
	case tool == "git_ops" && action == "analyze_diff":
		m.setPlan("analyze diff", planNow)
	case tool == "git_ops" && action == "semantic_commit", tool == "git_commit":
		m.markFirstNow("commit ")
	case tool == "git_push":
		m.markFirstNow("push ")
	}
}

func (m *model) planResult(tool, text string, failed bool) {
	action := ""
	if tool == "git_ops" {
		action = m.split.pendingAction
		m.split.pendingAction = ""
	}
	switch {
	case tool == "git_ops" && action == "analyze_diff":
		m.setState("analyze diff", resultState(failed))
	case tool == "git_ops" && action == "semantic_commit", tool == "git_commit":
		m.finishFirstNow("commit ", resultState(failed))
	case tool == "git_ops" && action == "split_commits":
		if !failed {
			m.loadSplitPlan(text)
		}
	case tool == "git_push":
		m.finishFirstNow("push ", resultState(failed))
	}
}

func resultState(failed bool) planState {
	if failed {
		return planFailed
	}
	return planDone
}

func (m *model) setPlan(text string, state planState) {
	for i := range m.split.side.plan {
		if m.split.side.plan[i].Text == text {
			m.split.side.plan[i].State = state
			return
		}
	}
	m.split.side.plan = append(m.split.side.plan, planItem{Text: text, State: state})
}

func (m *model) setState(prefix string, state planState) {
	for i := range m.split.side.plan {
		if m.split.side.plan[i].Text == prefix {
			m.split.side.plan[i].State = state
			return
		}
	}
}

func (m *model) markFirstNow(prefix string) {
	for i := range m.split.side.plan {
		if m.split.side.plan[i].State == planTodo && strings.HasPrefix(m.split.side.plan[i].Text, prefix) {
			m.split.side.plan[i].State = planNow
			return
		}
	}
}

func (m *model) finishFirstNow(prefix string, state planState) {
	for i := range m.split.side.plan {
		if m.split.side.plan[i].State == planNow && strings.HasPrefix(m.split.side.plan[i].Text, prefix) {
			m.split.side.plan[i].State = state
			return
		}
	}
}

// loadSplitPlan replaces the commit queue after split_commits succeeds.
func (m *model) loadSplitPlan(text string) {
	kept := make([]planItem, 0, len(m.split.side.plan))
	for _, item := range m.split.side.plan {
		if item.Text == "analyze diff" {
			kept = append(kept, item)
		}
	}
	var commits []string
	for _, line := range strings.Split(render.Sanitize(text), "\n") {
		if match := splitCommitPattern.FindStringSubmatch(strings.TrimSpace(line)); match != nil {
			commits = append(commits, strings.TrimSpace(match[1]))
		}
	}
	if len(commits) == 0 {
		return
	}
	for i, commit := range commits {
		kept = append(kept, planItem{Text: fmt.Sprintf("commit %d/%d %s", i+1, len(commits), commit), State: planTodo})
	}
	branch := render.Sanitize(m.git.branch)
	if branch == "" {
		branch = "branch"
	}
	kept = append(kept, planItem{Text: "push " + branch, State: planTodo})
	m.split.side.plan = kept
}

func (m *model) clearFinishedPlan() {
	if len(m.split.side.plan) == 0 {
		return
	}
	for _, item := range m.split.side.plan {
		if item.State != planDone && item.State != planFailed {
			return
		}
	}
	m.split.side.plan = nil
	m.split.side.offset = 0
}
