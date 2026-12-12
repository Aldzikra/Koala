package tui

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/aldzikra/koala/internal/cli/render"
)

// --- plan ---------------------------------------------------------------

func (m *model) planCall(tool string, args json.RawMessage) {
	m.rememberPlanArgs(args)
	action := m.beginAction(tool, args)
	m.planGitCall(tool, action)
	m.planRefactorCall(tool)
	m.planReviewCall(tool, action)
	m.planConflict(tool, args)
	if action == "branch_cleanup" {
		m.planCleanup(args)
	}
}

// beginAction records the git/github action so the result can match it.
func (m *model) beginAction(tool string, args json.RawMessage) string {
	switch tool {
	case "git_ops":
		action := render.GitOpsAction(args)
		m.split.pendingAction = action
		return action
	case "github_ops":
		action := render.GitHubAction(args)
		m.split.pendingAction = action
		return action
	case reviewTool, conflictTool:
		m.split.pendingAction = render.ReviewAction(args)
		return m.split.pendingAction
	}
	m.split.pendingAction = ""
	return ""
}

func (m *model) planGitCall(tool, action string) {
	switch tool {
	case "git_ops":
		switch action {
		case "analyze_diff":
			m.setPlan("analyze diff", planNow)
		case "semantic_commit":
			if m.hasPRPlan() {
				m.finishPrefix("create branch", planDone)
				m.markFirstNow("commit")
			} else {
				m.markFirstNow("commit ")
			}
		}
	case "git_switch":
		if planArgBool(m.split.pendingArgs, "create") {
			m.startPRPlan(m.planBase(m.split.pendingArgs))
			m.markFirstNow("create branch")
		}
	case "git_commit":
		if m.hasPRPlan() {
			m.finishPrefix("create branch", planDone)
			m.markFirstNow("commit")
		} else {
			m.markFirstNow("commit ")
		}
	case "git_push":
		if m.hasPRPlan() {
			m.finishPrefix("create branch", planDone)
			m.finishPrefix("commit", planDone)
			m.markFirstNow("push ")
		} else {
			m.markFirstNow("push ")
		}
	case "github_ops":
		switch action {
		case "pr_create":
			m.startPRPlan(m.planBase(m.split.pendingArgs))
			m.setPRPlanBranch(m.planBranch(m.split.pendingArgs))
			m.finishPrefix("create branch", planDone)
			m.finishPrefix("commit", planDone)
			m.markFirstNow("push ")
			m.markFirstNow("open PR")
		case "run_wait":
			m.setPlan("wait for checks", planNow)
		}
	}
}

func (m *model) planRefactorCall(tool string) {
	switch tool {
	case "code_inspect":
		m.setPlan("inspect code", planNow)
	case "docs_generate":
		m.setPlan("scan docs", planNow)
	case "edit_file", "apply_changes":
		if !m.markFirstNow("step ") {
			m.setPlan("apply changes", planNow)
		}
	case "run_checks":
		m.setPlan("run checks", planNow)
	}
}

func (m *model) planResult(tool, text string, failed bool) {
	action := m.consumeAction(tool)
	if tool == "git_ops" && action == "split_commits" {
		if !failed {
			m.loadSplitPlan(text)
		}
		return
	}
	m.planGitResult(tool, action, failed)
	m.planRefactorResult(tool, failed)
	m.planReviewResult(tool, action, failed)
	m.planConflictResult(tool, action, failed)
}

// consumeAction returns the action recorded by beginAction, if any.
func (m *model) consumeAction(tool string) string {
	switch tool {
	case "git_ops", "github_ops", reviewTool, conflictTool:
		action := m.split.pendingAction
		m.split.pendingAction = ""
		return action
	}
	return ""
}

func (m *model) planGitResult(tool, action string, failed bool) {
	switch tool {
	case "git_ops":
		switch action {
		case "analyze_diff":
			m.setState("analyze diff", resultState(failed))
		case "semantic_commit":
			m.finishFirstNow("commit", resultState(failed))
		}
	case "git_switch":
		m.finishFirstNow("create branch", resultState(failed))
	case "git_commit":
		m.finishFirstNow("commit", resultState(failed))
	case "git_push":
		m.finishFirstNow("push ", resultState(failed))
	case "github_ops":
		switch action {
		case "pr_create":
			m.finishPrefix("create branch", resultState(failed))
			m.finishPrefix("commit", resultState(failed))
			m.finishPrefix("push ", resultState(failed))
			m.finishFirstNow("open PR", resultState(failed))
		case "run_wait":
			m.finishFirstNow("wait for checks", resultState(failed))
		case "branch_cleanup":
			for _, step := range []string{"switch to ", "delete remote", "delete local"} {
				m.finishPrefix(step, resultState(failed))
			}
		}
	}
}

func (m *model) planRefactorResult(tool string, failed bool) {
	switch tool {
	case "code_inspect", "docs_generate":
		m.finishFirstNow("inspect code", resultState(failed))
		m.finishFirstNow("scan docs", resultState(failed))
		if !failed {
			m.turn.inspectDone = true
		}
	case "edit_file", "apply_changes":
		m.finishFirstNow("step ", resultState(failed))
		m.finishFirstNow("apply changes", resultState(failed))
	case "run_checks":
		m.finishFirstNow("run checks", resultState(failed))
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

func (m *model) markFirstNow(prefix string) bool {
	for i := range m.split.side.plan {
		if m.split.side.plan[i].State == planTodo && strings.HasPrefix(m.split.side.plan[i].Text, prefix) {
			m.split.side.plan[i].State = planNow
			return true
		}
	}
	return false
}

func (m *model) finishFirstNow(prefix string, state planState) {
	for i := range m.split.side.plan {
		if m.split.side.plan[i].State == planNow && strings.HasPrefix(m.split.side.plan[i].Text, prefix) {
			m.split.side.plan[i].State = state
			return
		}
	}
}

// finishPrefix completes the first pending item with prefix, whether it is
// still waiting or already marked as current.
func (m *model) finishPrefix(prefix string, state planState) {
	for i := range m.split.side.plan {
		item := m.split.side.plan[i]
		if strings.HasPrefix(item.Text, prefix) && item.State != planDone && item.State != planFailed {
			m.split.side.plan[i].State = state
			return
		}
	}
}

var numberedPlanPattern = regexp.MustCompile(`^\s*\d+[.)]\s+(.+)$`)

// loadPlanFromAnswer turns the model's numbered refactor plan into PLAN items,
// keeping the finished inspect step at the top.
func (m *model) loadPlanFromAnswer(text string) {
	var steps []string
	for _, line := range strings.Split(text, "\n") {
		if match := numberedPlanPattern.FindStringSubmatch(strings.TrimSpace(line)); match != nil {
			steps = append(steps, strings.TrimSpace(match[1]))
		}
	}
	if len(steps) == 0 {
		return
	}
	kept := make([]planItem, 0, len(steps)+1)
	kept = append(kept, planItem{Text: "inspect code", State: planDone})
	for i, step := range steps {
		kept = append(kept, planItem{
			Text:  fmt.Sprintf("step %d/%d %s", i+1, len(steps), render.Sanitize(step)),
			State: planTodo,
		})
	}
	m.split.side.plan = kept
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

// planCleanup lists the steps of a branch_cleanup call.
func (m *model) planCleanup(args json.RawMessage) {
	var in struct {
		Branch string `json:"branch"`
		Local  *bool  `json:"local"`
		Remote *bool  `json:"remote"`
	}
	_ = json.Unmarshal(args, &in)
	if target := strings.TrimSpace(in.Branch); target == "" || target == m.git.branch {
		base := render.Sanitize(m.git.base)
		if base == "" || base == render.Sanitize(m.git.branch) {
			base = "main"
		}
		m.setPlan("switch to "+base, planNow)
	}
	if in.Remote == nil || *in.Remote {
		m.setPlan("delete remote", planNow)
	}
	if in.Local == nil || *in.Local {
		m.setPlan("delete local", planNow)
	}
}
