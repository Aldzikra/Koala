// workflow_plan.go implements the scan and write modes of workflow_generate.
package tool

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/aldzikra/koala/internal/projectscan"
)

func (t *WorkflowTool) scan(ctx context.Context) (Result, error) {
	src, facts, err := t.scanFacts(ctx)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	plans, err := t.plans(ctx, src, facts, t.defaultBranch(ctx), "all", nil)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return truncated(renderWorkflowPlan(facts, plans)), nil
}

func (t *WorkflowTool) write(ctx context.Context, in workflowArgs) (Result, error) {
	matrix, err := workflowMatrix(in.MatrixOS)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	src, facts, err := t.scanFacts(ctx)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	plans, err := t.plans(ctx, src, facts, t.defaultBranch(ctx), in.Workflow, matrix)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if in.Security {
		addSecurityJob(plans)
	}
	if err := validateWorkflowPlans(plans, in.Overwrite); err != nil {
		return Result{Error: err.Error()}, nil
	}

	var sb strings.Builder
	for _, plan := range plans {
		result, err := writeRepoFile(ctx, t.repoSvc, t.repoRoot, plan.Path, plan.Content)
		if err != nil {
			return Result{Error: err.Error()}, nil
		}
		fmt.Fprintf(&sb, "wrote %s (%d lines, %d bytes, created: %v)\n",
			result.Path, lineCount(plan.Content), result.Bytes, result.Created)
		sb.WriteString("  jobs: " + strings.Join(plan.Jobs, ", ") + "\n")
		if plan.Exists {
			sb.WriteString("diff:\n")
			sb.WriteString(renderWorkflowDiff(plan.Path, plan.Old, plan.Content))
		}
	}
	return truncated(sb.String()), nil
}

func (t *WorkflowTool) scanFacts(ctx context.Context) (*readmeSource, projectscan.Facts, error) {
	if t.repoSvc == nil {
		return nil, projectscan.Facts{}, errors.New("repository service is not configured")
	}
	src := newReadmeSource(t.repoRoot, t.repoSvc, t.gitClient)
	facts, err := projectscan.Scan(ctx, src)
	if err != nil {
		return nil, projectscan.Facts{}, err
	}
	return src, facts, nil
}

func (t *WorkflowTool) defaultBranch(ctx context.Context) string {
	if t.gitClient == nil {
		return "main"
	}
	snapshot, err := t.gitClient.StatusSnapshot(ctx)
	if err != nil || strings.TrimSpace(snapshot.Base) == "" {
		return "main"
	}
	return snapshot.Base
}

func validateWorkflowPlans(plans []workflowPlan, overwrite bool) error {
	for _, plan := range plans {
		if err := validateWorkflowYAML(plan.Content); err != nil {
			return fmt.Errorf("%s is invalid: %w", plan.Path, err)
		}
		if plan.Exists && !overwrite {
			return fmt.Errorf("%s already exists; pass overwrite: true to replace it\n%s",
				plan.Path, renderWorkflowDiff(plan.Path, plan.Old, plan.Content))
		}
	}
	return nil
}

func validateWorkflowYAML(content string) error {
	var document map[string]any
	if err := yaml.Unmarshal([]byte(content), &document); err != nil {
		return err
	}
	if len(document) == 0 {
		return errors.New("workflow is empty")
	}
	jobs, ok := document["jobs"].(map[string]any)
	if !ok || len(jobs) == 0 {
		return errors.New("workflow must define at least one job")
	}
	return nil
}

func renderWorkflowPlan(facts projectscan.Facts, plans []workflowPlan) string {
	var sb strings.Builder
	sb.WriteString("workflow scan\n")
	sb.WriteString("languages: " + workflowLanguageList(facts) + "\n")
	if len(facts.CI) == 0 {
		sb.WriteString("existing workflows: none\n")
	} else {
		sb.WriteString("existing workflows:\n")
		for _, file := range facts.CI {
			sb.WriteString("  " + file + "\n")
		}
	}
	sb.WriteString("plans:\n")
	for _, plan := range plans {
		action := "create"
		if plan.Exists {
			action = "update"
		}
		fmt.Fprintf(&sb, "  %s (%s)\n", plan.Path, action)
		fmt.Fprintf(&sb, "    jobs: %s\n", strings.Join(plan.Jobs, ", "))
	}
	return sb.String()
}

func workflowLanguageList(facts projectscan.Facts) string {
	values := make([]string, 0, len(facts.Languages))
	for _, language := range facts.Languages {
		value := strings.TrimSpace(language.Language)
		if version := strings.TrimSpace(language.Version); version != "" {
			value += " " + version
		}
		values = append(values, value)
	}
	if len(values) == 0 {
		return "none"
	}
	return strings.Join(values, ", ")
}

func renderWorkflowDiff(path, oldContent, newContent string) string {
	oldLines := workflowLines(oldContent)
	newLines := workflowLines(newContent)
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(oldLines)-prefix && suffix < len(newLines)-prefix &&
		oldLines[len(oldLines)-1-suffix] == newLines[len(newLines)-1-suffix] {
		suffix++
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "--- %s\n+++ %s\n", path, path)
	for _, line := range oldLines[prefix : len(oldLines)-suffix] {
		sb.WriteString("-" + line + "\n")
	}
	for _, line := range newLines[prefix : len(newLines)-suffix] {
		sb.WriteString("+" + line + "\n")
	}
	return sb.String()
}

func workflowLines(text string) []string {
	trimmed := strings.TrimSuffix(text, "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

func workflowFileSet(ctx context.Context, src *readmeSource) (map[string]bool, error) {
	files, err := src.Files(ctx)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(files))
	for _, file := range files {
		set[file] = true
	}
	return set, nil
}

func workflowFileExists(ctx context.Context, src *readmeSource, name string, alternates ...string) (bool, error) {
	for _, candidate := range append([]string{name}, alternates...) {
		_, exists, err := workflowRead(ctx, src, candidate)
		if err != nil {
			return false, err
		}
		if exists {
			return true, nil
		}
	}
	return false, nil
}

func workflowRead(ctx context.Context, src *readmeSource, rel string) (string, bool, error) {
	content, exists, err := src.ReadFile(ctx, rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	return content, exists, nil
}
