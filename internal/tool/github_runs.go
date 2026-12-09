// github_runs.go implements GitHub Actions actions for github_ops.
package tool

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aldzikra/koala/pkg/gh"
)

const (
	defaultRunTimeout = 10 * time.Minute
	maxRunTimeout     = 30 * time.Minute
	failedLogLines    = 200
)

func (t *GitHubOpsTool) runsList(ctx context.Context, in githubOpsArgs) (Result, error) {
	runs, err := t.client.RunsList(ctx, gh.RunListOptions{
		Branch:   in.Branch,
		Workflow: in.Workflow,
		Limit:    in.Limit,
	})
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return truncated(formatRuns(runs)), nil
}

func (t *GitHubOpsTool) runView(ctx context.Context, in githubOpsArgs) (Result, error) {
	id, err := githubRunID(in.RunID)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	run, err := t.client.RunView(ctx, id)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return truncated(formatRun(run, t.failedLog(ctx, id, run))), nil
}

func (t *GitHubOpsTool) runRerun(ctx context.Context, in githubOpsArgs) (Result, error) {
	id, err := githubRunID(in.RunID)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if err := t.client.RunRerun(ctx, id, in.FailedOnly); err != nil {
		return Result{Error: err.Error()}, nil
	}
	scope := "the whole run"
	if in.FailedOnly {
		scope = "the failed jobs"
	}
	return Result{Content: fmt.Sprintf("rerunning %s of run %d", scope, id)}, nil
}

func (t *GitHubOpsTool) runWait(ctx context.Context, in githubOpsArgs) (Result, error) {
	id, err := githubRunID(in.RunID)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	run, err := t.client.WaitRun(ctx, id, runTimeout(in.Timeout))
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return Result{Error: fmt.Sprintf("stopped waiting for run %d", id)}, nil
		}
		return Result{Error: err.Error()}, nil
	}
	return truncated(formatRun(run, t.failedLog(ctx, id, run))), nil
}

// failedLog reads the failed job tail only when a run actually failed.
func (t *GitHubOpsTool) failedLog(ctx context.Context, id int64, run *gh.Run) map[string][]string {
	if run == nil || !checkFailed(run.Conclusion) {
		return nil
	}
	logs, err := t.client.FailedLog(ctx, id, failedLogLines)
	if err != nil {
		return nil
	}
	return logs
}

func runTimeout(minutes int) time.Duration {
	if minutes <= 0 {
		return defaultRunTimeout
	}
	timeout := time.Duration(minutes) * time.Minute
	if timeout > maxRunTimeout {
		return maxRunTimeout
	}
	return timeout
}

func githubRunID(id int64) (int64, error) {
	if id <= 0 {
		return 0, fmt.Errorf("run_id is required")
	}
	return id, nil
}
