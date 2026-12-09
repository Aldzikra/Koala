package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/aldzikra/koala/internal/checkrun"
	"github.com/aldzikra/koala/internal/projectscan"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
)

// checksTailLines bounds how much command output is shown.
const checksTailLines = 200

// RunChecksTool runs only the commands saved in the checks configuration.
type RunChecksTool struct {
	spec
	repoRoot string
	repoSvc  *repository.Service
	checks   ChecksConfig
	store    *ChangeStore
}

// NewRunChecks constructs the verification tool.
func NewRunChecks(repoRoot string, repoSvc *repository.Service, checks ChecksConfig, store *ChangeStore) *RunChecksTool {
	return &RunChecksTool{
		spec: spec{
			name:        "run_checks",
			description: "Run the test, lint, or build command saved in checks (requires confirmation; never a shell)",
			confirm:     true,
			schema: &llm.Schema{
				Type:        llm.SchemaObject,
				Description: "Parameters for run_checks",
				Properties: map[string]*llm.Schema{
					"which": {
						Type:        llm.SchemaString,
						Enum:        []string{"test", "lint", "build", "all"},
						Description: "Which saved check to run (default all)",
					},
				},
			},
		},
		repoRoot: repoRoot,
		repoSvc:  repoSvc,
		checks:   checks,
		store:    store,
	}
}

type runChecksArgs struct {
	Which string `json:"which"`
}

type namedCheck struct {
	name    string
	command string
}

// Run executes the selected checks.
func (t *RunChecksTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	in, err := decodeArgs[runChecksArgs](raw)
	if err != nil {
		return Result{}, err
	}
	selected, err := t.selectChecks(in.Which)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	if len(selected) == 0 {
		return truncated(t.suggest(ctx)), nil
	}
	for _, check := range selected {
		if _, err := checkrun.Split(check.command); err != nil {
			return Result{Error: fmt.Sprintf("checks.%s: %v", check.name, err)}, nil
		}
	}
	return truncated(t.runSelected(ctx, selected)), nil
}

func (t *RunChecksTool) selectChecks(which string) ([]namedCheck, error) {
	which = strings.ToLower(strings.TrimSpace(which))
	if which == "" {
		which = "all"
	}
	available := []namedCheck{
		{name: "test", command: t.checks.Test},
		{name: "lint", command: t.checks.Lint},
		{name: "build", command: t.checks.Build},
	}
	if which == "all" {
		var selected []namedCheck
		for _, check := range available {
			if strings.TrimSpace(check.command) != "" {
				selected = append(selected, check)
			}
		}
		return selected, nil
	}
	configured := 0
	for _, check := range available {
		if strings.TrimSpace(check.command) != "" {
			configured++
		}
	}
	for _, check := range available {
		if check.name != which {
			continue
		}
		if strings.TrimSpace(check.command) == "" {
			if configured == 0 {
				return nil, nil
			}
			return nil, fmt.Errorf("checks.%s is not configured", which)
		}
		return []namedCheck{check}, nil
	}
	return nil, fmt.Errorf("which must be test, lint, build, or all")
}

func (t *RunChecksTool) runSelected(ctx context.Context, selected []namedCheck) string {
	var out strings.Builder
	for _, check := range selected {
		if err := ctx.Err(); err != nil {
			fmt.Fprintf(&out, "CANCELLED %s\n", check.name)
			break
		}
		writeCheckResult(&out, t.runOne(ctx, check))
	}
	if strings.Contains(out.String(), "FAIL ") {
		t.writeRollbackHint(&out)
	}
	return out.String()
}

type checkResult struct {
	name     string
	command  string
	output   string
	exitCode int
	duration time.Duration
	startErr error
}

func (t *RunChecksTool) runOne(ctx context.Context, check namedCheck) checkResult {
	argv, err := checkrun.Split(check.command)
	if err != nil {
		return checkResult{name: check.name, command: check.command, startErr: err, exitCode: -1}
	}
	timeout := t.checks.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	started := time.Now()
	cmd := exec.CommandContext(runCtx, argv[0], argv[1:]...) //nolint:gosec // argv comes from validated config, never a shell
	cmd.Dir = t.repoRoot
	cmd.Env = os.Environ()
	combined, err := cmd.CombinedOutput()
	result := checkResult{
		name: check.name, command: check.command,
		output: string(combined), duration: time.Since(started),
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			result.exitCode = exitErr.ExitCode()
			return result
		}
		result.startErr = err
		result.exitCode = -1
	}
	return result
}

func writeCheckResult(out *strings.Builder, result checkResult) {
	status := "PASS"
	if result.exitCode != 0 {
		status = "FAIL"
	}
	detail := fmt.Sprintf("%s %s · %s · %s", status, result.name, result.command, result.duration.Round(time.Millisecond))
	if result.startErr != nil {
		fmt.Fprintf(out, "%s\n  could not start: %v\n", detail, result.startErr)
		return
	}
	fmt.Fprintf(out, "%s · exit %d\n", detail, result.exitCode)
	tail := tailLines(result.output, checksTailLines)
	for _, line := range tail {
		fmt.Fprintf(out, "  %s\n", line)
	}
}

func tailLines(text string, limit int) []string {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	return lines
}

func (t *RunChecksTool) writeRollbackHint(out *strings.Builder) {
	if token := t.store.LastToken(); token != "" {
		fmt.Fprintf(out, "\nrollback with apply_changes {\"rollback\":%q}\n", token)
	}
}

// suggest lists deterministic commands for the developer to save. Nothing runs.
func (t *RunChecksTool) suggest(ctx context.Context) string {
	facts, err := projectscan.Scan(ctx, newReadmeSource(t.repoRoot, t.repoSvc, git.New(t.repoRoot)))
	var out strings.Builder
	out.WriteString("checks are not configured; nothing was run.\n")
	out.WriteString("Save only the commands you want Koala to run:\n")
	suggestions := suggestChecks(facts, err)
	if len(suggestions) == 0 {
		out.WriteString("  koala config set checks.test \"<your test command>\"\n")
	}
	for _, suggestion := range suggestions {
		fmt.Fprintf(&out, "  koala config set checks.%s %q\n", suggestion.name, suggestion.command)
	}
	return out.String()
}

func suggestChecks(facts projectscan.Facts, scanErr error) []namedCheck {
	if scanErr != nil {
		return []namedCheck{{name: "test", command: "make test"}}
	}
	var suggestions []namedCheck
	seen := map[string]bool{}
	for _, command := range facts.Commands {
		name := checkName(command.Name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		suggestions = append(suggestions, namedCheck{name: name, command: command.Command})
	}
	for _, fallback := range languageFallbacks(facts) {
		if !seen[fallback.name] {
			suggestions = append(suggestions, fallback)
		}
	}
	sort.Slice(suggestions, func(i, j int) bool { return suggestions[i].name < suggestions[j].name })
	return suggestions
}

func checkName(raw string) string {
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "test"):
		return "test"
	case strings.Contains(lower, "lint") || strings.Contains(lower, "vet") || strings.Contains(lower, "check"):
		return "lint"
	case strings.Contains(lower, "build"):
		return "build"
	}
	return ""
}

func languageFallbacks(facts projectscan.Facts) []namedCheck {
	for _, language := range facts.Languages {
		switch strings.ToLower(language.Language) {
		case "go":
			return []namedCheck{
				{name: "test", command: "go test ./..."},
				{name: "lint", command: "go vet ./..."},
				{name: "build", command: "go build ./..."},
			}
		case "javascript", "typescript", "node":
			return []namedCheck{
				{name: "test", command: "npm test"},
				{name: "lint", command: "npm run lint"},
				{name: "build", command: "npm run build"},
			}
		}
	}
	return nil
}
