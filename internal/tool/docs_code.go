package tool

import (
	"bytes"
	"go/format"
	"go/parser"
	"go/token"
)

// sameGoCode reports whether two Go sources have the same declarations and
// statements. Parsing without comments drops every doc comment, so a
// comment-only edit compares equal.
func sameGoCode(path, before, after string) bool {
	left, ok := normalizedGo(path, before)
	if !ok {
		return false
	}
	right, ok := normalizedGo(path, after)
	if !ok {
		return false
	}
	return left == right
}

func normalizedGo(path, source string) (string, bool) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, source, 0)
	if err != nil {
		return "", false
	}
	var out bytes.Buffer
	if err := format.Node(&out, fset, file); err != nil {
		return "", false
	}
	return out.String(), true
}
