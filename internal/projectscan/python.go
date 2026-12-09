package projectscan

import (
	"regexp"
	"strings"
)

func expandPythonRequirements(requirements string) []Dependency {
	var deps []Dependency
	for _, line := range strings.Split(requirements, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
			continue
		}
		name := line
		version := ""
		if idx := strings.IndexAny(name, "=<>~! "); idx >= 0 {
			version = strings.TrimSpace(name[idx:])
			version = strings.TrimLeft(version, "=<>~! ")
			name = strings.TrimSpace(name[:idx])
		}
		deps = append(deps, Dependency{Name: strings.ToLower(name), Version: version})
	}
	return deps
}

func pythonRequirement(pyproject, setupPy string) string {
	if value := tomlPackageValue(pyproject, "requires-python"); value != "" {
		return value
	}
	match := regexp.MustCompile(`python_requires\s*=\s*["']([^"']+)["']`).FindStringSubmatch(setupPy)
	if len(match) == 2 {
		return match[1]
	}
	return ""
}

func pythonDependenciesFromPyproject(pyproject string) []Dependency {
	inDeps := false
	var deps []Dependency
	for _, line := range strings.Split(pyproject, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "dependencies") && strings.Contains(line, "[") {
			inDeps = true
			line = strings.TrimSpace(line[strings.Index(line, "[")+1:])
		}
		if !inDeps {
			continue
		}
		if idx := strings.Index(line, "]"); idx >= 0 {
			line = line[:idx]
			inDeps = false
		}
		for _, part := range strings.Split(line, ",") {
			part = strings.Trim(strings.TrimSpace(part), `"'`)
			if part == "" {
				continue
			}
			name := part
			version := ""
			if idx := strings.IndexAny(name, "=<>~! "); idx >= 0 {
				version = strings.TrimSpace(name[idx:])
				version = strings.TrimLeft(version, "=<>~! ")
				name = strings.TrimSpace(name[:idx])
			}
			deps = append(deps, Dependency{Name: strings.ToLower(name), Version: version})
		}
	}
	return deps
}
