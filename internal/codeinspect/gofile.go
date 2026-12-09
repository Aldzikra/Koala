package codeinspect

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
)

func inspectGo(file, content string, limits Limits) (FileMetrics, []FuncMetrics, []Finding) {
	fm := FileMetrics{Path: file, Language: "go", Lines: countLines(content)}
	fm.CodeLines = codeLines(content, "//", true)
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, file, content, parser.ParseComments)
	if err != nil || parsed == nil {
		findings := []Finding{findingFor("parse_error", SeverityLow, file, 1,
			"Go parser could not read this file", "Fix the syntax error before refactoring.", false)}
		return fm, nil, findings
	}

	var funcs []FuncMetrics
	findings := make([]Finding, 0, 8)
	for _, decl := range parsed.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		metric := goFuncMetric(file, fn, fset)
		funcs = append(funcs, metric)
		fm.LongestFunction = max(fm.LongestFunction, metric.Lines)
		if metric.Lines > limits.Function {
			fm.FunctionsOverLimit++
		}
		findings = append(findings, goFuncFindings(file, metric, limits)...)
	}
	findings = append(findings, goDocFindings(file, parsed, fset)...)
	findings = append(findings, todoFindings(file, content)...)
	if fm.Lines > limits.File {
		addFinding(&findings, findingFor("long_file", SeverityMedium, file, 1,
			fmt.Sprintf("file has %d lines (limit %d)", fm.Lines, limits.File),
			"Split the file by responsibility into smaller, focused files.", false))
	}
	return fm, funcs, findings
}

// goFuncMetric converts one function declaration into its metrics.
func goFuncMetric(file string, fn *ast.FuncDecl, fset *token.FileSet) FuncMetrics {
	start := fset.Position(fn.Pos()).Line
	end := fset.Position(fn.End()).Line
	name := fn.Name.Name
	if recv := receiverName(fn.Recv); recv != "" {
		name = recv + "." + name
	}
	return FuncMetrics{
		Path: file, Name: name, StartLine: start, EndLine: end,
		Lines:      end - start + 1,
		Complexity: cyclomatic(fn.Body),
		Params:     fieldCount(fn.Type.Params),
		Nesting:    blockNesting(fn.Body),
	}
}

func goFuncFindings(file string, metric FuncMetrics, limits Limits) []Finding {
	var findings []Finding
	if metric.Lines > limits.Function {
		addFinding(&findings, findingFor("long_func", SeverityMedium, file, metric.StartLine,
			fmt.Sprintf("function %s has %d lines (limit %d)", metric.Name, metric.Lines, limits.Function),
			"Extract cohesive steps into helper functions and prefer early returns.", false))
	}
	if metric.Complexity > limits.Complexity {
		addFinding(&findings, findingFor("complex_func", SeverityHigh, file, metric.StartLine,
			fmt.Sprintf("function %s has cyclomatic complexity %d (limit %d)",
				metric.Name, metric.Complexity, limits.Complexity),
			"Flatten branches with guard clauses, split decisions, and extract helpers.", false))
	}
	if metric.Nesting > limits.Nesting {
		addFinding(&findings, findingFor("deep_nesting", SeverityMedium, file, metric.StartLine,
			fmt.Sprintf("function %s nests %d levels (limit %d)", metric.Name, metric.Nesting, limits.Nesting),
			"Use early returns or guard clauses to reduce nesting.", false))
	}
	if metric.Params > limits.Params {
		addFinding(&findings, findingFor("many_params", SeverityLow, file, metric.StartLine,
			fmt.Sprintf("function %s has %d parameters (limit %d)", metric.Name, metric.Params, limits.Params),
			"Group related parameters into a parameter object.", false))
	}
	return findings
}

func receiverName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	switch typ := recv.List[0].Type.(type) {
	case *ast.StarExpr:
		if ident, ok := typ.X.(*ast.Ident); ok {
			return ident.Name
		}
	case *ast.Ident:
		return typ.Name
	}
	return ""
}

func fieldCount(fields *ast.FieldList) int {
	if fields == nil {
		return 0
	}
	count := 0
	for _, field := range fields.List {
		if len(field.Names) == 0 {
			count++
			continue
		}
		count += len(field.Names)
	}
	return count
}

func cyclomatic(body *ast.BlockStmt) int {
	if body == nil {
		return 1
	}
	complexity := 1
	ast.Inspect(body, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
			complexity++
		case *ast.CaseClause:
			if n.List != nil {
				complexity++
			}
		case *ast.CommClause:
			if n.Comm != nil {
				complexity++
			}
		case *ast.BinaryExpr:
			if n.Op == token.LAND || n.Op == token.LOR {
				complexity++
			}
		}
		return true
	})
	return complexity
}

func blockNesting(body *ast.BlockStmt) int {
	if body == nil {
		return 0
	}
	return statementNesting(body.List, 0)
}

func statementNesting(stmts []ast.Stmt, depth int) int {
	deepest := depth
	for _, stmt := range stmts {
		deepest = max(deepest, nestingOfStmt(stmt, depth))
	}
	return deepest
}

func nestingOfStmt(stmt ast.Stmt, depth int) int {
	switch s := stmt.(type) {
	case *ast.IfStmt:
		return nestedBody(depth, s.Body, s.Else)
	case *ast.ForStmt:
		return nestedBody(depth, s.Body, nil)
	case *ast.RangeStmt:
		return nestedBody(depth, s.Body, nil)
	case *ast.SwitchStmt:
		return nestedBody(depth, s.Body, nil)
	case *ast.TypeSwitchStmt:
		return nestedBody(depth, s.Body, nil)
	case *ast.SelectStmt:
		return nestedBody(depth, s.Body, nil)
	case *ast.BlockStmt:
		return statementNesting(s.List, depth)
	}
	return depth
}

func nestedBody(depth int, body *ast.BlockStmt, otherwise ast.Stmt) int {
	deepest := statementNesting(body.List, depth+1)
	if otherwise != nil {
		deepest = max(deepest, nestingOfStmt(otherwise, depth+1))
	}
	return deepest
}

func goDocFindings(file string, parsed *ast.File, fset *token.FileSet) []Finding {
	var findings []Finding
	for _, decl := range parsed.Decls {
		switch node := decl.(type) {
		case *ast.FuncDecl:
			if node.Name.IsExported() && node.Doc == nil {
				line := fset.Position(node.Pos()).Line
				addFinding(&findings, missingDoc(file, line, "func", node.Name.Name))
			}
		case *ast.GenDecl:
			findings = append(findings, genDeclDocFindings(file, node, fset)...)
		}
	}
	return findings
}

func genDeclDocFindings(file string, decl *ast.GenDecl, fset *token.FileSet) []Finding {
	var findings []Finding
	kind := strings.ToLower(decl.Tok.String())
	for _, spec := range decl.Specs {
		if ident, line, ok := exportedSpec(spec, decl, fset); ok {
			addFinding(&findings, missingDoc(file, line, kind, ident))
		}
	}
	return findings
}

func exportedSpec(spec ast.Spec, decl *ast.GenDecl, fset *token.FileSet) (string, int, bool) {
	switch s := spec.(type) {
	case *ast.TypeSpec:
		if s.Name.IsExported() && s.Doc == nil && decl.Doc == nil {
			return s.Name.Name, fset.Position(s.Pos()).Line, true
		}
	case *ast.ValueSpec:
		if s.Doc != nil || decl.Doc != nil || len(s.Names) == 0 {
			return "", 0, false
		}
		if s.Names[0].IsExported() {
			return s.Names[0].Name, fset.Position(s.Pos()).Line, true
		}
	}
	return "", 0, false
}

func missingDoc(file string, line int, kind, name string) Finding {
	return findingFor("missing_doc", SeverityLow, file, line,
		fmt.Sprintf("exported %s %s has no doc comment", kind, name),
		fmt.Sprintf("Add a doc comment that starts with %q.", name), false)
}

func todoFindings(file, content string) []Finding {
	var findings []Finding
	for i, line := range strings.Split(content, "\n") {
		upper := strings.ToUpper(line)
		if !strings.Contains(upper, "TODO") && !strings.Contains(upper, "FIXME") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		addFinding(&findings, findingFor("todo", SeverityLow, file, i+1,
			"unresolved marker: "+trimmed,
			"Resolve the marker or link it to a tracked issue.", false))
	}
	return findings
}
