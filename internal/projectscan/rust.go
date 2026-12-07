package projectscan

import "strings"

func cargoEdition(cargoToml string) string {
	if edition := tomlPackageValue(cargoToml, "edition"); edition != "" {
		return edition
	}
	return tomlPackageValue(cargoToml, "rust-version")
}

func cargoDependencies(cargoToml string) []Dependency {
	var deps []Dependency
	section := ""
	for _, line := range strings.Split(cargoToml, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.Trim(line, "[]")
			continue
		}
		if section != "dependencies" && section != "dev-dependencies" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		version := strings.Trim(strings.TrimSpace(value), `"`)
		if strings.HasPrefix(version, "{") {
			version = tomlInlineVersion(version)
		}
		deps = append(deps, Dependency{Name: strings.TrimSpace(key), Version: version})
	}
	return deps
}

func tomlInlineVersion(value string) string {
	value = strings.Trim(value, "{} ")
	for _, field := range strings.Split(value, ",") {
		key, rest, ok := strings.Cut(field, "=")
		if ok && strings.TrimSpace(key) == "version" {
			return strings.Trim(strings.TrimSpace(rest), `"`)
		}
	}
	return ""
}

func tomlPackageValue(toml, key string) string {
	section := ""
	for _, line := range strings.Split(toml, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.Trim(line, "[]")
			continue
		}
		if section != "package" && section != "project" {
			continue
		}
		field, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(field) != key {
			continue
		}
		return strings.Trim(strings.TrimSpace(value), `"'`)
	}
	return ""
}
