package gh

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/aldzikra/koala/pkg/git"
)

const runFields = "databaseId,displayTitle,workflowName,event,status,conclusion,headBranch,createdAt,url"

// RunListOptions filters workflow runs.
type RunListOptions struct {
	Branch   string
	Workflow string
	Limit    int
}

// RunsList returns recent workflow runs.
func (c *Client) RunsList(ctx context.Context, opts RunListOptions) ([]Run, error) {
	limit := opts.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	args := []string{"run", "list", "--limit", strconv.Itoa(limit), "--json", runFields}
	if branch := strings.TrimSpace(opts.Branch); branch != "" {
		args = append(args, "--branch", branch)
	}
	if workflow := strings.TrimSpace(opts.Workflow); workflow != "" {
		args = append(args, "--workflow", workflow)
	}
	var runs []Run
	if err := c.runJSON(ctx, &runs, args...); err != nil {
		return nil, err
	}
	return runs, nil
}

// RunView returns one run with its jobs and steps.
func (c *Client) RunView(ctx context.Context, id int64) (*Run, error) {
	var run Run
	args := []string{"run", "view", strconv.FormatInt(id, 10), "--json", runFields + ",jobs"}
	if err := c.runJSON(ctx, &run, args...); err != nil {
		return nil, err
	}
	return &run, nil
}

// RunRerun reruns a whole run, or only its failed jobs.
func (c *Client) RunRerun(ctx context.Context, id int64, failedOnly bool) error {
	args := []string{"run", "rerun", strconv.FormatInt(id, 10)}
	if failedOnly {
		args = append(args, "--failed")
	}
	_, err := c.run(ctx, args...)
	return err
}

// WaitRun blocks until a run finishes or timeout elapses, then returns the run.
func (c *Client) WaitRun(ctx context.Context, id int64, timeout time.Duration) (*Run, error) {
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	_, watchErr := c.runLong(ctx, timeout, "run", "watch", strconv.FormatInt(id, 10),
		"--exit-status", "--interval", "10")
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	run, err := c.RunView(ctx, id)
	if err != nil {
		if watchErr != nil {
			return nil, watchErr
		}
		return nil, err
	}
	return run, nil
}

// FailedLog returns the tail of the failed log for each failed job.
func (c *Client) FailedLog(ctx context.Context, id int64, maxLines int) (map[string][]string, error) {
	if maxLines <= 0 {
		maxLines = 200
	}
	out, err := c.run(ctx, "run", "view", strconv.FormatInt(id, 10), "--log-failed")
	if err != nil {
		return nil, err
	}
	return parseFailedLog(out, maxLines), nil
}

func parseFailedLog(out string, maxLines int) map[string][]string {
	logs := make(map[string][]string)
	for _, raw := range strings.Split(out, "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		job, line := splitLogLine(raw)
		logs[job] = append(logs[job], git.RedactSecrets(line))
	}
	for job, lines := range logs {
		if len(lines) > maxLines {
			logs[job] = lines[len(lines)-maxLines:]
		}
	}
	return logs
}

func splitLogLine(raw string) (string, string) {
	parts := strings.SplitN(raw, "\t", 3)
	switch len(parts) {
	case 3:
		return strings.TrimSpace(parts[0]), parts[2]
	case 2:
		return strings.TrimSpace(parts[0]), parts[1]
	default:
		return "run", raw
	}
}

// Workflow is one GitHub Actions workflow file.
type Workflow struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Path  string `json:"path"`
	State string `json:"state"`
}

// WorkflowList lists workflow files in the repository.
func (c *Client) WorkflowList(ctx context.Context, limit int) ([]Workflow, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var workflows []Workflow
	args := []string{"workflow", "list", "--limit", strconv.Itoa(limit), "--json", "id,name,path,state"}
	if err := c.runJSON(ctx, &workflows, args...); err != nil {
		return nil, err
	}
	return workflows, nil
}
