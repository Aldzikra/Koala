// github_format.go renders pull requests, checks, runs, and comments as compact
// text that the transcript formatters can colour later.
package tool

import (
	"fmt"
	"sort"
	"strings"

	"github.com/aldzikra/koala/pkg/gh"
)

func formatPR(pr *gh.PullRequest) string {
	if pr == nil {
		return "no pull request"
	}
	var sb strings.Builder
	_, _ = fmt.Fprintf(&sb, "#%d %s\n", pr.Number, pr.Title)
	_, _ = fmt.Fprintf(&sb, "state %s · draft %s · review %s · mergeable %s\n",
		blank(pr.State, "unknown"), yesNo(pr.IsDraft), blank(pr.ReviewDecision, "none"),
		blank(pr.Mergeable, "unknown"))
	_, _ = fmt.Fprintf(&sb, "branch %s → %s\n", blank(pr.HeadRefName, "?"), blank(pr.BaseRefName, "?"))
	if pr.Author != "" {
		_, _ = fmt.Fprintf(&sb, "author %s\n", pr.Author)
	}
	if pr.URL != "" {
		_, _ = fmt.Fprintf(&sb, "url %s\n", pr.URL)
	}
	writeChecks(&sb, pr.Checks)
	return sb.String()
}

func writeChecks(sb *strings.Builder, checks []gh.Check) {
	if len(checks) == 0 {
		return
	}
	sb.WriteString("checks:\n")
	for _, check := range checks {
		_, _ = fmt.Fprintf(sb, "  %s %s %s\n", checkMark(check), blank(check.Name, "check"), checkState(check))
	}
}

func formatPRList(list []gh.PullRequest) string {
	if len(list) == 0 {
		return "no pull requests"
	}
	var sb strings.Builder
	for _, pr := range list {
		_, _ = fmt.Fprintf(&sb, "#%d %s %s %s %s → %s  %s\n",
			pr.Number, blank(pr.State, "?"), yesNo(pr.IsDraft), blank(pr.ReviewDecision, "-"),
			blank(pr.HeadRefName, "?"), blank(pr.BaseRefName, "?"), pr.Title)
	}
	return sb.String()
}

func formatComments(comments []gh.ReviewComment) string {
	if len(comments) == 0 {
		return "no comments"
	}
	var sb strings.Builder
	for _, comment := range comments {
		where := comment.Kind
		if comment.Path != "" {
			where = fmt.Sprintf("%s %s:%d", comment.Kind, comment.Path, comment.Line)
		}
		_, _ = fmt.Fprintf(&sb, "%s @%s: %s\n", where, blank(comment.Author, "?"), singleLine(comment.Body))
	}
	return sb.String()
}

func formatRuns(runs []gh.Run) string {
	if len(runs) == 0 {
		return "no workflow runs"
	}
	var sb strings.Builder
	for _, run := range runs {
		_, _ = fmt.Fprintf(&sb, "%d %s %s/%s %s %s\n",
			run.ID, blank(run.WorkflowName, run.Name), blank(run.Status, "?"),
			blank(run.Conclusion, "-"), blank(run.HeadBranch, "?"), run.CreatedAt)
	}
	return sb.String()
}

func formatRun(run *gh.Run, logs map[string][]string) string {
	if run == nil {
		return "no workflow run"
	}
	var sb strings.Builder
	_, _ = fmt.Fprintf(&sb, "run %d %s %s/%s branch %s\n",
		run.ID, blank(run.WorkflowName, run.Name), blank(run.Status, "?"),
		blank(run.Conclusion, "-"), blank(run.HeadBranch, "?"))
	if run.URL != "" {
		_, _ = fmt.Fprintf(&sb, "url %s\n", run.URL)
	}
	if len(run.Jobs) > 0 {
		sb.WriteString("jobs:\n")
		for _, job := range run.Jobs {
			writeJob(&sb, job)
		}
	}
	writeFailedLogs(&sb, logs)
	return sb.String()
}

func writeJob(sb *strings.Builder, job gh.Job) {
	_, _ = fmt.Fprintf(sb, "  %s job %s %s\n", runMark(job.Conclusion), job.Name, blank(job.Conclusion, "?"))
	for _, step := range job.Steps {
		_, _ = fmt.Fprintf(sb, "    %s %s %s\n", runMark(step.Conclusion), step.Name, blank(step.Conclusion, step.Status))
	}
}

func writeFailedLogs(sb *strings.Builder, logs map[string][]string) {
	if len(logs) == 0 {
		return
	}
	jobs := make([]string, 0, len(logs))
	for job := range logs {
		jobs = append(jobs, job)
	}
	sort.Strings(jobs)
	for _, job := range jobs {
		_, _ = fmt.Fprintf(sb, "failed log %s (last %d lines):\n", job, len(logs[job]))
		for _, line := range logs[job] {
			sb.WriteString("  " + line + "\n")
		}
	}
}

func checkMark(check gh.Check) string {
	switch strings.ToUpper(check.Conclusion) {
	case "SUCCESS", "PASS", "NEUTRAL", "SKIPPED":
		return "ok"
	case "FAILURE", "FAIL", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE":
		return "fail"
	default:
		return "…"
	}
}

func checkState(check gh.Check) string {
	if check.Conclusion != "" {
		return check.Conclusion
	}
	return blank(check.Status, "pending")
}

func runMark(conclusion string) string {
	switch strings.ToUpper(conclusion) {
	case "SUCCESS":
		return "ok"
	case "FAILURE", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE":
		return "fail"
	default:
		return "…"
	}
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

func blank(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func singleLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
