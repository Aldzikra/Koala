package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/aldzikra/koala/internal/codeinspect"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
)

const defaultFindingLimit = 30

// CodeInspectTool reports size, complexity, duplicates, and documentation gaps.
type CodeInspectTool struct {
	spec
	repoRoot string
	repoSvc  *repository.Service
	limits   codeinspect.Limits
}

// NewCodeInspect constructs the read-only inspection tool.
func NewCodeInspect(repoRoot string, repoSvc *repository.Service, limits codeinspect.Limits) *CodeInspectTool {
	return &CodeInspectTool{
		spec: spec{
			name:        "code_inspect",
			description: "Measure files, functions, duplication, and missing docs, then list refactor findings with suggestions",
			schema: &llm.Schema{
				Type:        llm.SchemaObject,
				Description: "Parameters for code_inspect",
				Properties: map[string]*llm.Schema{
					"path": {
						Type:        llm.SchemaString,
						Description: "Repository-relative file or directory to inspect (default: the whole repository)",
					},
					"limit_findings": {
						Type:        llm.SchemaInteger,
						Description: "Maximum findings to print (default 30)",
					},
				},
			},
		},
		repoRoot: repoRoot,
		repoSvc:  repoSvc,
		limits:   limits.WithDefaults(),
	}
}

type codeInspectArgs struct {
	Path          string `json:"path"`
	LimitFindings int    `json:"limit_findings"`
}

// scopedCodeSource restricts a Source to the files under the requested path.
type scopedCodeSource struct {
	codeinspect.Source
	files []string
}

func (s scopedCodeSource) Files(context.Context) ([]string, error) { return s.files, nil }

// Run inspects the requested scope.
func (t *CodeInspectTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	in, err := decodeArgs[codeInspectArgs](raw)
	if err != nil {
		return Result{}, err
	}
	base := newReadmeSource(t.repoRoot, t.repoSvc, git.New(t.repoRoot))
	files, err := base.Files(ctx)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	scoped, err := scopeSource(base, files, in.Path)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	report, err := codeinspect.Inspect(ctx, scoped, codeinspect.Options{Limits: t.limits})
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	limit := in.LimitFindings
	if limit <= 0 {
		limit = defaultFindingLimit
	}
	return truncated(formatInspectReport(report, limit)), nil
}

// scopeSource keeps the files equal to path or below it.
func scopeSource(base codeinspect.Source, files []string, rawPath string) (codeinspect.Source, error) {
	path := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rawPath)), "./")
	if path == "" || path == "." {
		return scopedCodeSource{Source: base, files: files}, nil
	}
	if filepath.IsAbs(path) || path == ".." || strings.HasPrefix(path, "../") {
		return nil, fmt.Errorf("path %q must stay inside the repository", rawPath)
	}
	var scoped []string
	for _, file := range files {
		if file == path || strings.HasPrefix(file, path+"/") {
			scoped = append(scoped, file)
		}
	}
	if len(scoped) == 0 {
		return nil, fmt.Errorf("no tracked source files matched %q", rawPath)
	}
	return scopedCodeSource{Source: base, files: scoped}, nil
}

func formatInspectReport(report codeinspect.Report, limit int) string {
	var out strings.Builder
	fmt.Fprintf(&out, "Inspected %d files · %d functions · %d duplicate blocks · %d findings\n",
		len(report.Files), len(report.Functions), len(report.Duplicates), len(report.Findings))
	writeLongFiles(&out, report.Files)
	writeFindings(&out, report.Findings, limit)
	return out.String()
}

func writeLongFiles(out *strings.Builder, files []codeinspect.FileMetrics) {
	rows := 0
	for _, file := range files {
		if file.FunctionsOverLimit == 0 && file.LongestFunction == 0 {
			continue
		}
		if rows == 0 {
			out.WriteString("\nLargest files:\n")
		}
		fmt.Fprintf(out, "  %s · %d lines (%d code) · longest function %d · %d over limit\n",
			file.Path, file.Lines, file.CodeLines, file.LongestFunction, file.FunctionsOverLimit)
		rows++
		if rows == 8 {
			return
		}
	}
}

func writeFindings(out *strings.Builder, findings []codeinspect.Finding, limit int) {
	if len(findings) == 0 {
		out.WriteString("\nNo findings at the configured limits.\n")
		return
	}
	shown := min(limit, len(findings))
	fmt.Fprintf(out, "\nFindings (%d, showing %d):\n", len(findings), shown)
	for _, finding := range findings[:shown] {
		approx := ""
		if finding.Approx {
			approx = " (approx)"
		}
		fmt.Fprintf(out, "  %-6s %s:%d %s%s\n    %s\n    → %s\n",
			finding.Severity, finding.Path, finding.Line, finding.Kind, approx,
			finding.Message, finding.Suggestion)
	}
	if shown < len(findings) {
		fmt.Fprintf(out, "\n%d more findings; raise limit_findings to see them.\n", len(findings)-shown)
	}
}
