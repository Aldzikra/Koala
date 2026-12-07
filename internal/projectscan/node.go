package projectscan

import (
	"encoding/json"
	"sort"
)

func packageJSONDependencies(packageJSON string) []Dependency {
	var parsed struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal([]byte(packageJSON), &parsed); err != nil {
		return nil
	}
	var deps []Dependency
	for name, version := range parsed.Dependencies {
		deps = append(deps, Dependency{Name: name, Version: version})
	}
	for name, version := range parsed.DevDependencies {
		deps = append(deps, Dependency{Name: name, Version: version})
	}
	sort.Slice(deps, func(i, j int) bool { return deps[i].Name < deps[j].Name })
	return deps
}

func packageJSONEngine(packageJSON, key string) string {
	var parsed struct {
		Engines map[string]string `json:"engines"`
	}
	if err := json.Unmarshal([]byte(packageJSON), &parsed); err != nil {
		return ""
	}
	return parsed.Engines[key]
}

func packageJSONCommands(packageJSON string) []Command {
	var parsed struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal([]byte(packageJSON), &parsed); err != nil || len(parsed.Scripts) == 0 {
		return nil
	}
	names := make([]string, 0, len(parsed.Scripts))
	for name := range parsed.Scripts {
		names = append(names, name)
	}
	sort.Strings(names)
	commands := make([]Command, 0, len(names))
	for _, name := range names {
		commands = append(commands, Command{Name: name, Command: "npm run " + name, Description: parsed.Scripts[name]})
	}
	return commands
}
