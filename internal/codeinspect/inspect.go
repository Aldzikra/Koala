package codeinspect

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"
)

// Inspect reads every supported source file through src and returns metrics,
// functions, duplicate blocks, and findings.
func Inspect(ctx context.Context, src Source, opts Options) (Report, error) {
	limits := opts.Limits.WithDefaults()
	files, err := src.Files(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("list files: %w", err)
	}
	sort.Strings(files)

	var report Report
	contents := make(map[string]string)
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		lang := DetectLanguage(file)
		if lang == "" {
			continue
		}
		content, ok, readErr := src.ReadFile(ctx, file)
		if readErr != nil || !ok {
			continue
		}
		fm, fns, findings := inspectFile(file, lang, content, limits)
		report.Files = append(report.Files, fm)
		report.Functions = append(report.Functions, fns...)
		report.Findings = append(report.Findings, findings...)
		contents[file] = content
	}

	report.Duplicates = findDuplicates(contents)
	report.Findings = append(report.Findings, duplicateFindings(report.Duplicates)...)
	sortReport(&report)
	fillEmpty(&report)
	return report, nil
}

// fillEmpty makes the JSON shape stable: every list is present even when a
// report has no rows for it.
func fillEmpty(report *Report) {
	if report.Files == nil {
		report.Files = []FileMetrics{}
	}
	if report.Functions == nil {
		report.Functions = []FuncMetrics{}
	}
	if report.Duplicates == nil {
		report.Duplicates = []Duplicate{}
	}
	if report.Findings == nil {
		report.Findings = []Finding{}
	}
}

func inspectFile(file, lang, content string, limits Limits) (FileMetrics, []FuncMetrics, []Finding) {
	if lang == "go" {
		return inspectGo(file, content, limits)
	}
	return inspectHeuristic(file, lang, content, limits)
}

// DetectLanguage maps a path to the analyzer that understands it. Go is fully
// parsed; the other languages are approximated from indentation and keywords.
func DetectLanguage(file string) string {
	switch strings.ToLower(path.Ext(file)) {
	case ".go":
		return "go"
	case ".js", ".jsx", ".mjs", ".cjs":
		return "javascript"
	case ".ts", ".tsx":
		return "typescript"
	case ".py":
		return "python"
	case ".rs":
		return "rust"
	case ".java":
		return "java"
	case ".kt", ".kts":
		return "kotlin"
	case ".cs":
		return "csharp"
	case ".php":
		return "php"
	case ".rb":
		return "ruby"
	}
	return ""
}

func countLines(content string) int {
	if content == "" {
		return 0
	}
	lines := strings.Count(content, "\n")
	if !strings.HasSuffix(content, "\n") {
		lines++
	}
	return lines
}

func sortReport(report *Report) {
	sort.Slice(report.Files, func(i, j int) bool { return report.Files[i].Path < report.Files[j].Path })
	sort.Slice(report.Functions, func(i, j int) bool {
		if report.Functions[i].Path != report.Functions[j].Path {
			return report.Functions[i].Path < report.Functions[j].Path
		}
		return report.Functions[i].StartLine < report.Functions[j].StartLine
	})
	sort.Slice(report.Duplicates, func(i, j int) bool {
		a, b := report.Duplicates[i], report.Duplicates[j]
		if a.PathA != b.PathA {
			return a.PathA < b.PathA
		}
		if a.LineA != b.LineA {
			return a.LineA < b.LineA
		}
		if a.PathB != b.PathB {
			return a.PathB < b.PathB
		}
		return a.LineB < b.LineB
	})
	rank := map[Severity]int{SeverityHigh: 0, SeverityMedium: 1, SeverityLow: 2}
	sort.SliceStable(report.Findings, func(i, j int) bool {
		a, b := report.Findings[i], report.Findings[j]
		if rank[a.Severity] != rank[b.Severity] {
			return rank[a.Severity] < rank[b.Severity]
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Kind < b.Kind
	})
}

func addFinding(list *[]Finding, finding Finding) {
	*list = append(*list, finding)
}

func findingFor(kind string, severity Severity, file string, line int, message, suggestion string, approx bool) Finding {
	return Finding{
		Kind: kind, Severity: severity, Path: file, Line: line,
		Message: message, Suggestion: suggestion, Approx: approx,
	}
}

// codeLines counts non-empty lines that are not comment-only. The comment
// prefixes are the common markers for the language family.
func codeLines(content, lineComment string, block bool) int {
	count := 0
	inBlock := false
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if inBlock {
			if strings.Contains(line, "*/") {
				inBlock = false
			}
			continue
		}
		if line == "" {
			continue
		}
		if block && strings.HasPrefix(line, "/*") {
			if !strings.Contains(line, "*/") {
				inBlock = true
			}
			continue
		}
		if lineComment != "" && strings.HasPrefix(line, lineComment) {
			continue
		}
		if lineComment == "#" && strings.HasPrefix(line, "#") {
			continue
		}
		count++
	}
	return count
}
