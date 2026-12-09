package projectscan

import (
	"context"
	"regexp"
	"sort"
	"strings"
)

var (
	groupPattern = regexp.MustCompile(`(?m)^\s*(\w+)\s*:?=\s*(\w+)\.Group\(\s*"([^"]+)"\s*\)`)
	routePattern = regexp.MustCompile(`(\w+)\.(GET|POST|PUT|PATCH|DELETE)\(\s*"([^"]+)"`)
)

func detectRoutes(ctx context.Context, src Source, files []string) []Route {
	var routes []Route
	seen := make(map[string]bool)
	for _, file := range files {
		if !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			continue
		}
		content, ok := readText(ctx, src, file)
		if !ok {
			continue
		}
		prefixes := make(map[string]string)
		for _, match := range groupPattern.FindAllStringSubmatch(content, -1) {
			parent := prefixes[match[2]]
			prefixes[match[1]] = joinRoutePath(parent, match[3])
		}
		for _, match := range routePattern.FindAllStringSubmatch(content, -1) {
			full := joinRoutePath(prefixes[match[1]], match[3])
			key := match[2] + " " + full
			if seen[key] || len(routes) >= 200 {
				continue
			}
			seen[key] = true
			routes = append(routes, Route{Method: match[2], Path: full})
		}
	}
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].Path != routes[j].Path {
			return routes[i].Path < routes[j].Path
		}
		return routes[i].Method < routes[j].Method
	})
	return routes
}

func joinRoutePath(prefix, sub string) string {
	if prefix == "" {
		return sub
	}
	if sub == "" {
		return prefix
	}
	return strings.TrimRight(prefix, "/") + "/" + strings.TrimLeft(sub, "/")
}
