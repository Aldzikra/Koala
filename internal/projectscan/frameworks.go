package projectscan

import "strings"

var frameworkMatchers = []struct {
	name  string
	match func(string) bool
}{
	{"gin", func(s string) bool { return strings.Contains(s, "gin-gonic/gin") }},
	{"cobra", func(s string) bool { return strings.Contains(s, "spf13/cobra") }},
	{"viper", func(s string) bool { return strings.Contains(s, "spf13/viper") }},
	{"bubbletea", func(s string) bool { return strings.Contains(s, "charmbracelet/bubbletea") }},
	{"lipgloss", func(s string) bool { return strings.Contains(s, "charmbracelet/lipgloss") }},
	{"bubbles", func(s string) bool { return strings.Contains(s, "charmbracelet/bubbles") }},
	{"pgx", func(s string) bool { return strings.Contains(s, "jackc/pgx") }},
	{"gorm", func(s string) bool { return strings.Contains(s, "gorm.io/gorm") }},
	{"sqlite", func(s string) bool {
		return strings.Contains(s, "modernc.org/sqlite") || strings.Contains(s, "mattn/go-sqlite3")
	}},
	{"genai", func(s string) bool { return strings.Contains(s, "google.golang.org/genai") }},
	{"anthropic-sdk-go", func(s string) bool { return strings.Contains(s, "anthropics/anthropic-sdk-go") }},
	{"next", func(s string) bool { return s == "next" }},
	{"react", func(s string) bool { return s == "react" }},
	{"tailwindcss", func(s string) bool { return s == "tailwindcss" }},
	{"express", func(s string) bool { return s == "express" }},
	{"axum", func(s string) bool { return s == "axum" }},
	{"tokio", func(s string) bool { return s == "tokio" }},
	{"fastapi", func(s string) bool { return s == "fastapi" }},
	{"django", func(s string) bool { return s == "django" || s == "Django" }},
}

func detectFrameworks(goMod, packageJSON, cargoToml, requirements, pyproject string) []Dependency {
	deps := append([]Dependency{}, goModDependencies(goMod)...)
	deps = append(deps, packageJSONDependencies(packageJSON)...)
	deps = append(deps, cargoDependencies(cargoToml)...)
	deps = append(deps, expandPythonRequirements(requirements)...)
	deps = append(deps, pythonDependenciesFromPyproject(pyproject)...)

	var out []Dependency
	seen := make(map[string]bool)
	for _, matcher := range frameworkMatchers {
		for _, dep := range deps {
			if seen[matcher.name] || !matcher.match(dep.Name) {
				continue
			}
			seen[matcher.name] = true
			out = append(out, Dependency{Name: matcher.name, Version: cleanVersion(dep.Version)})
			break
		}
	}
	return out
}
