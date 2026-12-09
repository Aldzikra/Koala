package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/codeinspect"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
)

// DocsGenerateTool scans documentation gaps and writes documentation-only
// changes.
type DocsGenerateTool struct {
	spec
	repoRoot string
	repoSvc  *repository.Service
	runner   *changeRunner
	limits   codeinspect.Limits
}

// NewDocsGenerate constructs the documentation tool.
func NewDocsGenerate(repoRoot string, repoSvc *repository.Service, store *ChangeStore, limits codeinspect.Limits) *DocsGenerateTool {
	return &DocsGenerateTool{
		spec: spec{
			name:        "docs_generate",
			description: "Scan undocumented exported symbols and related docs, or write documentation-only changes (write requires confirmation)",
			confirm:     true,
			schema: &llm.Schema{
				Type:        llm.SchemaObject,
				Description: "Parameters for docs_generate",
				Properties: map[string]*llm.Schema{
					"mode": {
						Type:        llm.SchemaString,
						Enum:        []string{"scan", "write"},
						Description: "scan reports gaps; write applies documentation-only changes",
					},
					"path": {
						Type:        llm.SchemaString,
						Description: "Repository-relative file or directory to document",
					},
					"changes": {
						Type:        llm.SchemaArray,
						Items:       applyChangesSchema().Properties["changes"].Items,
						Description: "Documentation changes; edits may only touch comments or .md files under docs/ and README",
					},
				},
				Required: []string{"mode"},
			},
		},
		repoRoot: repoRoot,
		repoSvc:  repoSvc,
		runner:   newChangeRunner(repoRoot, repoSvc, store),
		limits:   limits.WithDefaults(),
	}
}

type docsArgs struct {
	Mode    string   `json:"mode"`
	Path    string   `json:"path"`
	Changes []Change `json:"changes"`
}

// NeedsConfirmation asks only when writing.
func (t *DocsGenerateTool) NeedsConfirmation(raw json.RawMessage) bool {
	in, err := decodeArgs[docsArgs](raw)
	if err != nil {
		return true
	}
	return !strings.EqualFold(strings.TrimSpace(in.Mode), "scan")
}

// Run scans or writes documentation.
func (t *DocsGenerateTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	in, err := decodeArgs[docsArgs](raw)
	if err != nil {
		return Result{}, err
	}
	switch strings.ToLower(strings.TrimSpace(in.Mode)) {
	case "scan":
		return t.scan(ctx, in.Path)
	case "write":
		outcome, err := t.runner.apply(ctx, in.Changes, docsOnlyGuard)
		if err != nil {
			return Result{Error: err.Error()}, nil
		}
		return Result{Content: fmt.Sprintf("%s\nrollback token: %s", outcome.summary(), outcome.token)}, nil
	default:
		return Result{Error: "mode must be scan or write"}, nil
	}
}

func (t *DocsGenerateTool) scan(ctx context.Context, rawPath string) (Result, error) {
	base := newReadmeSource(t.repoRoot, t.repoSvc, git.New(t.repoRoot))
	files, err := base.Files(ctx)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	scoped, err := scopeSource(base, files, rawPath)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	report, err := codeinspect.Inspect(ctx, scoped, codeinspect.Options{Limits: t.limits})
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	return truncated(t.formatScan(ctx, files, report, rawPath)), nil
}

func (t *DocsGenerateTool) formatScan(ctx context.Context, files []string, report codeinspect.Report, rawPath string) string {
	var out strings.Builder
	missing := 0
	out.WriteString("Undocumented exported symbols:\n")
	for _, finding := range report.Findings {
		if finding.Kind != "missing_doc" {
			continue
		}
		missing++
		fmt.Fprintf(&out, "  %s:%d %s\n", finding.Path, finding.Line, finding.Message)
	}
	if missing == 0 {
		out.WriteString("  none\n")
	}
	out.WriteString("\nRelevant documentation:\n")
	for _, file := range files {
		if !isDocsPath(file) {
			continue
		}
		mention := ""
		if pathMentions(ctx, t.repoSvc, t.repoRoot, file, rawPath) {
			mention = " · mentions " + scopeLabel(rawPath)
		}
		fmt.Fprintf(&out, "  %s%s\n", file, mention)
	}
	out.WriteString("\nwrite mode may add doc comments, create docs/<package>.md, and update docs/*.md or README; code changes are rejected.\n")
	return out.String()
}

func isDocsPath(file string) bool {
	lower := strings.ToLower(file)
	if lower == "readme" || lower == "readme.md" {
		return true
	}
	return strings.HasPrefix(lower, "docs/") && strings.HasSuffix(lower, ".md")
}

func scopeLabel(rawPath string) string {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" || trimmed == "." {
		return "the repository"
	}
	return trimmed
}

func pathMentions(ctx context.Context, repoSvc *repository.Service, root, file, rawPath string) bool {
	label := scopeLabel(rawPath)
	if label == "the repository" {
		return false
	}
	label = strings.TrimSuffix(strings.ReplaceAll(label, "\\", "/"), "/")
	content, err := repoSvc.ReadFile(ctx, root, file)
	if err != nil || content.Truncated {
		return false
	}
	return strings.Contains(content.Content, label)
}

// docsOnlyGuard accepts .md files under docs/ and README, and source edits
// that leave all code untouched.
func docsOnlyGuard(file, before string, existed bool, after string) error {
	if isDocsPath(file) {
		return nil
	}
	if !existed {
		return fmt.Errorf("%s: documentation mode may only create README or docs/*.md", file)
	}
	if strings.HasSuffix(strings.ToLower(file), ".go") {
		if !sameGoCode(file, before, after) {
			return fmt.Errorf("%s: documentation mode must not change Go code", file)
		}
		return nil
	}
	if stripNonComment(before) != stripNonComment(after) {
		return fmt.Errorf("%s: documentation mode must not change code", file)
	}
	return nil
}

// stripNonComment keeps only non-comment, non-blank lines for comparison.
func stripNonComment(content string) string {
	var kept []string
	inBlock := false
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if inBlock {
			if strings.Contains(line, "*/") {
				inBlock = false
			}
			continue
		}
		if strings.HasPrefix(line, "/*") {
			if !strings.Contains(line, "*/") {
				inBlock = true
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "*") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}
