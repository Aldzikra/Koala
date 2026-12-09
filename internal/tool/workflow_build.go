// workflow_build.go turns project facts into GitHub Actions YAML.
package tool

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/aldzikra/koala/internal/projectscan"
)

var workflowLanguageOrder = []string{"go", "node", "rust", "python"}

var (
	workflowVersionRE = regexp.MustCompile(`\d+(?:\.\d+){0,2}`)
	workflowBranchRE  = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	workflowOSRE      = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

type workflowStack struct {
	Language string
	Version  string
	Template *stackTemplate
}

type stackTemplate struct {
	Language string           `yaml:"language"`
	Setup    []map[string]any `yaml:"setup"`
	Release  []map[string]any `yaml:"release"`
}

type workflowPlan struct {
	Kind    string
	Path    string
	Content string
	Jobs    []string
	Old     string
	Exists  bool
}

type workflowStep struct {
	Name    string
	Command string
	Todo    string
}

// plans builds every requested workflow file from one repository scan.
func (t *WorkflowTool) plans(ctx context.Context, src *readmeSource, facts projectscan.Facts, branch, requested string, matrix []string) ([]workflowPlan, error) {
	stacks, err := detectWorkflowStacks(facts, t.templates)
	if err != nil {
		return nil, err
	}
	goreleaser, err := workflowFileExists(ctx, src, ".goreleaser.yaml", ".goreleaser.yml")
	if err != nil {
		return nil, err
	}
	kinds, err := workflowKinds(requested, goreleaser)
	if err != nil {
		return nil, err
	}
	files, err := workflowFileSet(ctx, src)
	if err != nil {
		return nil, err
	}

	plans := make([]workflowPlan, 0, len(kinds))
	for _, kind := range kinds {
		content, jobs, err := renderWorkflow(kind, stacks, facts, branch, matrix, files)
		if err != nil {
			return nil, err
		}
		rel := path.Join(".github", "workflows", kind+".yml")
		old, exists, err := workflowRead(ctx, src, rel)
		if err != nil {
			return nil, err
		}
		plans = append(plans, workflowPlan{
			Kind: kind, Path: rel, Content: content, Jobs: jobs, Old: old, Exists: exists,
		})
	}
	return plans, nil
}

func detectWorkflowStacks(facts projectscan.Facts, templates fs.FS) ([]workflowStack, error) {
	versions := make(map[string]string, len(facts.Languages))
	for _, language := range facts.Languages {
		versions[language.Language] = language.Version
	}
	stacks := make([]workflowStack, 0, len(versions))
	for _, language := range workflowLanguageOrder {
		raw, ok := versions[language]
		if !ok {
			continue
		}
		version := workflowVersion(language, raw)
		template, err := loadWorkflowTemplate(templates, language, version)
		if err != nil {
			return nil, err
		}
		stacks = append(stacks, workflowStack{Language: language, Version: version, Template: template})
	}
	if len(stacks) == 0 {
		return nil, errors.New("no supported language detected (go, node, rust, or python)")
	}
	return stacks, nil
}

func workflowKinds(requested string, goreleaser bool) ([]string, error) {
	all := []string{"ci", "pr-checks"}
	if goreleaser {
		all = append(all, "release")
	}
	switch strings.TrimSpace(requested) {
	case "", "ci":
		return []string{"ci"}, nil
	case "pr-checks":
		return []string{"pr-checks"}, nil
	case "release":
		if !goreleaser {
			return nil, errors.New("release requires .goreleaser.yaml or .goreleaser.yml")
		}
		return []string{"release"}, nil
	case "all":
		return all, nil
	default:
		return nil, fmt.Errorf("unknown workflow %q (use ci, pr-checks, release, or all)", requested)
	}
}

func renderWorkflow(kind string, stacks []workflowStack, facts projectscan.Facts, branch string, matrix []string, files map[string]bool) (string, []string, error) {
	header, err := workflowHeader(kind, branch)
	if err != nil {
		return "", nil, err
	}
	var sb strings.Builder
	sb.WriteString(header)
	sb.WriteString("jobs:\n")

	jobs := make([]string, 0, len(stacks)*3)
	for _, stack := range stacks {
		if kind == "release" {
			if len(stack.Template.Release) == 0 {
				return "", nil, errors.New("release workflow is only generated for Go projects with GoReleaser")
			}
			if err := writeWorkflowJob(&sb, "release", stack.Template.Release, matrix, nil); err != nil {
				return "", nil, err
			}
			jobs = append(jobs, "release")
			continue
		}
		for _, step := range workflowSteps(kind) {
			job := step
			if len(stacks) > 1 {
				job += "-" + stack.Language
			}
			extra := []workflowStep{
				{Name: "Install dependencies", Command: workflowInstall(stack.Language, files), Todo: "install"},
				{Name: workflowStepTitle(step), Command: findWorkflowCommand(facts.Commands, step, stack.Language, len(stacks) == 1), Todo: step},
			}
			if err := writeWorkflowJob(&sb, job, stack.Template.Setup, matrix, extra); err != nil {
				return "", nil, err
			}
			jobs = append(jobs, job)
		}
	}
	return sb.String(), jobs, nil
}

func workflowHeader(kind, branch string) (string, error) {
	branch = workflowBranch(branch)
	switch kind {
	case "ci":
		return fmt.Sprintf("name: CI\non:\n  push:\n    branches: [%s]\n  workflow_dispatch:\n"+
			"permissions:\n  contents: read\nconcurrency:\n  group: ci-${{ github.ref }}\n  cancel-in-progress: true\n",
			yamlValue(branch)), nil
	case "pr-checks":
		return "name: PR checks\non:\n  pull_request:\n" +
			"permissions:\n  contents: read\nconcurrency:\n  group: pr-checks-${{ github.ref }}\n  cancel-in-progress: true\n", nil
	case "release":
		return "name: Release\non:\n  push:\n    tags: [v*]\n" +
			"permissions:\n  contents: write\nconcurrency:\n  group: release-${{ github.ref }}\n  cancel-in-progress: false\n", nil
	default:
		return "", fmt.Errorf("unknown workflow kind %q", kind)
	}
}

func writeWorkflowJob(sb *strings.Builder, name string, setup []map[string]any, matrix []string, extra []workflowStep) error {
	fmt.Fprintf(sb, "  %s:\n", yamlValue(name))
	if len(matrix) > 0 {
		sb.WriteString("    strategy:\n      matrix:\n        os:\n")
		for _, value := range matrix {
			fmt.Fprintf(sb, "          - %s\n", yamlValue(value))
		}
		sb.WriteString("    runs-on: ${{ matrix.os }}\n")
	} else {
		sb.WriteString("    runs-on: ubuntu-latest\n")
	}
	sb.WriteString("    steps:\n")
	if err := writeWorkflowSteps(sb, setup); err != nil {
		return err
	}
	for _, step := range extra {
		if strings.TrimSpace(step.Command) == "" {
			fmt.Fprintf(sb, "      # TODO: add %s command\n", step.Todo)
			continue
		}
		fmt.Fprintf(sb, "      - name: %s\n        run: %s\n", yamlValue(step.Name), yamlValue(step.Command))
	}
	return nil
}

func writeWorkflowSteps(sb *strings.Builder, steps []map[string]any) error {
	if len(steps) == 0 {
		return nil
	}
	data, err := yaml.Marshal(steps)
	if err != nil {
		return fmt.Errorf("encode workflow steps: %w", err)
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		sb.WriteString("      " + line + "\n")
	}
	return nil
}

func workflowSteps(kind string) []string {
	if kind == "pr-checks" {
		return []string{"lint", "test"}
	}
	return []string{"lint", "test", "build"}
}

func workflowStepTitle(step string) string {
	switch step {
	case "lint":
		return "Lint"
	case "test":
		return "Test"
	default:
		return "Build"
	}
}

func findWorkflowCommand(commands []projectscan.Command, step, language string, allowAny bool) string {
	if command := matchWorkflowCommand(commands, step, language, true); command != "" {
		return command
	}
	if allowAny {
		return matchWorkflowCommand(commands, step, language, false)
	}
	return ""
}

func matchWorkflowCommand(commands []projectscan.Command, step, language string, filter bool) string {
	exact, loose := "", ""
	for _, command := range commands {
		isNode := strings.HasPrefix(command.Command, "npm ")
		if filter && (language == "node") != isNode {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(command.Name))
		switch {
		case name == step:
			exact = command.Command
		case loose == "" && strings.Contains(name, step):
			loose = command.Command
		}
	}
	if exact != "" {
		return exact
	}
	return loose
}

func workflowInstall(language string, files map[string]bool) string {
	switch language {
	case "go":
		return "go mod download"
	case "rust":
		return "cargo fetch"
	case "node":
		if files["package-lock.json"] || files["npm-shrinkwrap.json"] {
			return "npm ci"
		}
		return "npm install"
	case "python":
		if files["requirements.txt"] {
			return "pip install -r requirements.txt"
		}
		if files["pyproject.toml"] {
			return "pip install -e ."
		}
	}
	return ""
}

func workflowMatrix(values []string) ([]string, error) {
	matrix := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if !workflowOSRE.MatchString(value) {
			return nil, fmt.Errorf("invalid matrix_os %q", value)
		}
		matrix = append(matrix, value)
	}
	return matrix, nil
}

func workflowBranch(branch string) string {
	branch = strings.TrimSpace(branch)
	if branch == "" || !workflowBranchRE.MatchString(branch) {
		return "main"
	}
	return branch
}
