package projectscan

import (
	"sort"
	"strings"
)

const maxTreeLines = 120

var treeSkipSegments = map[string]bool{
	"vendor": true, "node_modules": true, "bin": true, "dist": true,
}

type treeNode struct {
	name     string
	isDir    bool
	children map[string]*treeNode
}

func renderProjectTree(dirs map[string]bool, files []string) string {
	root := &treeNode{children: make(map[string]*treeNode)}
	for dir := range dirs {
		insertTreePath(root, dir, true)
	}
	for _, file := range files {
		insertTreePath(root, file, false)
	}

	var lines []string
	walkTree(root, "", &lines)
	if len(lines) >= maxTreeLines {
		lines = append(lines, "… (tree truncated)")
	}
	return strings.Join(lines, "\n")
}

func insertTreePath(root *treeNode, p string, isDir bool) {
	parts := strings.Split(p, "/")
	current := root
	for i, part := range parts {
		if treeSkipSegments[part] {
			return
		}
		child, ok := current.children[part]
		if !ok {
			child = &treeNode{name: part, children: make(map[string]*treeNode)}
			current.children[part] = child
		}
		if i == len(parts)-1 {
			child.isDir = isDir
		}
		current = child
	}
}

func walkTree(node *treeNode, prefix string, lines *[]string) {
	names := sortedChildren(node)
	for i, name := range names {
		if len(*lines) >= maxTreeLines {
			return
		}
		child := node.children[name]
		connector := "├── "
		nextPrefix := prefix + "│   "
		if i == len(names)-1 {
			connector = "└── "
			nextPrefix = prefix + "    "
		}
		label := name
		if child.isDir {
			label += "/"
		}
		*lines = append(*lines, prefix+connector+label)
		if child.isDir && len(child.children) > 0 {
			walkTree(child, nextPrefix, lines)
		}
	}
}

func sortedChildren(node *treeNode) []string {
	names := make([]string, 0, len(node.children))
	for name := range node.children {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		left, right := node.children[names[i]], node.children[names[j]]
		if left.isDir != right.isDir {
			return left.isDir
		}
		return left.name < right.name
	})
	return names
}
