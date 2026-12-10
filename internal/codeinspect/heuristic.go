package codeinspect

import (
	"fmt"
	"regexp"
	"strings"
)

// Heuristic analyzers approximate function boundaries from language keywords
// and indentation. They are intentionally conservative: every finding is marked
// Approx so callers can caveat it.
type funcStart struct {
	name   string
	params int
	brace  bool
}

var (
	jsFunction = regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)\s*\(([^)]*)\)`)
	jsArrow    = regexp.MustCompile(`^\s*(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s*)?\(([^)]*)\)\s*=>`)
	jsMethod   = regexp.MustCompile(`^\s*(?:async\s+)?([A-Za-z_$][\w$]*)\s*\([^)]*\)\s*\{`)
	pyFunc     = regexp.MustCompile(`^\s*(?:async\s+)?def\s+(\w+)\s*\(([^)]*)\)`)
	rustFunc   = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?fn\s+(\w+)\s*(?:<[^>]*>)?\s*\(([^)]*)\)`)
	javaFunc   = regexp.MustCompile(`^\s*(?:(?:public|private|protected|internal|static|final|abstract|override|suspend|open|async|virtual|sealed)\s+)*[\w<>\[\],.]+\s+(\w+)\s*\(([^)]*)\)\s*\{`)
	phpFunc    = regexp.MustCompile(`^\s*(?:(?:public|private|protected|static|final|abstract)\s+)*function\s+(\w+)\s*\(([^)]*)\)`)
	rubyFunc   = regexp.MustCompile(`^\s*def\s+(?:self\.)?(\w+[?!=]?)`)

	branchPattern = regexp.MustCompile(`\b(if|for|while|case|catch|elif|unless|when|match|except|else\s+if)\b|&&|\|\||\?`)
)

func inspectHeuristic(file, lang, content string, limits Limits) (FileMetrics, []FuncMetrics, []Finding) {
	lines := strings.Split(content, "\n")
	fm := FileMetrics{Path: file, Language: lang, Lines: countLines(content), Approx: true}
	fm.CodeLines = codeLines(content, commentPrefix(lang), blockComments(lang))
	var funcs []FuncMetrics
	var findings []Finding
	for i := 0; i < len(lines); i++ {
		start, ok := functionStart(lang, lines[i])
		if !ok {
			continue
		}
		end := functionEnd(lines, i, start.brace)
		metric := FuncMetrics{
			Path: file, Name: start.name, StartLine: i + 1, EndLine: end + 1,
			Lines: end - i + 1, Params: start.params, Nesting: nestingHeuristic(lines, i, end),
			Complexity: complexityHeuristic(lines, i, end), Approx: true,
		}
		funcs = append(funcs, metric)
		fm.LongestFunction = max(fm.LongestFunction, metric.Lines)
		if metric.Lines > limits.Function {
			fm.FunctionsOverLimit++
		}
		findings = append(findings, heuristicFuncFindings(file, metric, limits)...)
		findings = append(findings, heuristicDocFinding(file, lang, lines, i, start.name)...)
	}
	findings = append(findings, todoFindings(file, content)...)
	if fm.Lines > limits.File {
		addFinding(&findings, findingFor("long_file", SeverityMedium, file, 1,
			fmt.Sprintf("file has %d lines (limit %d)", fm.Lines, limits.File),
			"Split the file by responsibility into smaller, focused files.", true))
	}
	return fm, funcs, findings
}

func functionStart(lang, line string) (funcStart, bool) {
	switch lang {
	case "javascript", "typescript":
		return firstMatch(line, jsFunction, jsArrow, jsMethod)
	case "python":
		return firstMatch(line, pyFunc)
	case "rust":
		return firstMatch(line, rustFunc)
	case "java", "kotlin", "csharp":
		return firstMatch(line, javaFunc)
	case "php":
		return firstMatch(line, phpFunc)
	case "ruby":
		return firstMatch(line, rubyFunc)
	}
	return funcStart{}, false
}

func firstMatch(line string, patterns ...*regexp.Regexp) (funcStart, bool) {
	for _, pattern := range patterns {
		match := pattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		start := funcStart{name: match[1], brace: strings.Contains(line, "{")}
		if len(match) > 2 {
			start.params = countParams(match[2])
		}
		if start.name == "if" || start.name == "for" || start.name == "while" {
			continue
		}
		return start, true
	}
	return funcStart{}, false
}

func countParams(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	count := 0
	for _, part := range strings.Split(raw, ",") {
		if strings.TrimSpace(part) != "" {
			count++
		}
	}
	return count
}

func functionEnd(lines []string, start int, brace bool) int {
	if brace {
		return braceEnd(lines, start)
	}
	return indentEnd(lines, start)
}

func braceEnd(lines []string, start int) int {
	depth, seen := 0, false
	for i := start; i < len(lines); i++ {
		for _, r := range lines[i] {
			switch r {
			case '{':
				depth++
				seen = true
			case '}':
				depth--
			}
		}
		if seen && depth <= 0 {
			return i
		}
	}
	return len(lines) - 1
}

func indentEnd(lines []string, start int) int {
	base := indentWidth(lines[start])
	for i := start + 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}
		if indentWidth(lines[i]) <= base {
			return i - 1
		}
	}
	return len(lines) - 1
}

func indentWidth(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}

func complexityHeuristic(lines []string, start, end int) int {
	complexity := 1
	for _, line := range lines[start : end+1] {
		complexity += len(branchPattern.FindAllString(stripLineComment(line), -1))
	}
	return complexity
}

func nestingHeuristic(lines []string, start, end int) int {
	base := indentWidth(lines[start])
	unit := 2
	if base == 0 && start+1 <= end && indentWidth(lines[start+1]) >= 4 {
		unit = 4
	}
	deepest := 0
	for _, line := range lines[start : end+1] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		depth := (indentWidth(line) - base) / unit
		deepest = max(deepest, depth)
	}
	return deepest
}

func stripLineComment(line string) string {
	for _, marker := range []string{"//", "#"} {
		if idx := strings.Index(line, marker); idx >= 0 {
			return line[:idx]
		}
	}
	return line
}

func heuristicFuncFindings(file string, metric FuncMetrics, limits Limits) []Finding {
	var findings []Finding
	if metric.Lines > limits.Function {
		addFinding(&findings, findingFor("long_func", SeverityMedium, file, metric.StartLine,
			fmt.Sprintf("function %s has %d lines (limit %d)", metric.Name, metric.Lines, limits.Function),
			"Extract cohesive steps into helper functions and prefer early returns.", true))
	}
	if metric.Complexity > limits.Complexity {
		addFinding(&findings, findingFor("complex_func", SeverityHigh, file, metric.StartLine,
			fmt.Sprintf("function %s has estimated complexity %d (limit %d)",
				metric.Name, metric.Complexity, limits.Complexity),
			"Flatten branches with guard clauses, split decisions, and extract helpers.", true))
	}
	if metric.Nesting > limits.Nesting {
		addFinding(&findings, findingFor("deep_nesting", SeverityMedium, file, metric.StartLine,
			fmt.Sprintf("function %s nests about %d levels (limit %d)", metric.Name, metric.Nesting, limits.Nesting),
			"Use early returns or guard clauses to reduce nesting.", true))
	}
	if metric.Params > limits.Params {
		addFinding(&findings, findingFor("many_params", SeverityLow, file, metric.StartLine,
			fmt.Sprintf("function %s has %d parameters (limit %d)", metric.Name, metric.Params, limits.Params),
			"Group related parameters into a parameter object.", true))
	}
	return findings
}

func heuristicDocFinding(file, lang string, lines []string, start int, name string) []Finding {
	if !heuristicExported(lang, lines[start], name) {
		return nil
	}
	for i := start - 1; i >= 0; i-- {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			continue
		}
		if isDocLine(trimmed) {
			return nil
		}
		break
	}
	return []Finding{findingFor("missing_doc", SeverityLow, file, start+1,
		fmt.Sprintf("exported %s %s has no documentation", lang, name),
		fmt.Sprintf("Add a doc comment above %s that starts with its name.", name), true)}
}

func heuristicExported(lang, line, name string) bool {
	switch lang {
	case "rust":
		return strings.Contains(line, "pub ")
	case "javascript", "typescript":
		return strings.Contains(line, "export ")
	case "python":
		return !strings.HasPrefix(name, "_")
	default:
		return len(name) > 0 && name[0] >= 'A' && name[0] <= 'Z'
	}
}

func isDocLine(line string) bool {
	for _, prefix := range []string{"//", "#", "/*", "*", "\"\"\"", "'''", "--"} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func commentPrefix(lang string) string {
	switch lang {
	case "python", "ruby":
		return "#"
	case "php":
		return "//"
	}
	return "//"
}

func blockComments(lang string) bool {
	switch lang {
	case "python", "ruby":
		return false
	}
	return true
}
