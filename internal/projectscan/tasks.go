package projectscan

import (
	"context"
	"regexp"
	"strings"
)

func readCommands(ctx context.Context, src Source, name string) []Command {
	content, ok := readText(ctx, src, name)
	if !ok {
		return nil
	}
	switch name {
	case "Makefile":
		return parseMakefile(content)
	case "justfile":
		return parseJustfile(content)
	default:
		return nil
	}
}

func parseMakefile(content string) []Command {
	var commands []Command
	pending := ""
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			pending = strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(line, "\t") {
			continue
		}
		match := regexp.MustCompile(`^([A-Za-z0-9_.-]+)\s*:`).FindStringSubmatch(trimmed)
		if len(match) != 2 || strings.HasPrefix(match[1], ".") {
			pending = ""
			continue
		}
		commands = append(commands, Command{Name: match[1], Command: "make " + match[1], Description: pending})
		pending = ""
	}
	return commands
}

func parseJustfile(content string) []Command {
	var commands []Command
	pending := ""
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") {
			pending = strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			continue
		}
		if trimmed == "" {
			continue
		}
		match := regexp.MustCompile(`^([A-Za-z0-9_-]+)\s*:`).FindStringSubmatch(trimmed)
		if len(match) != 2 {
			pending = ""
			continue
		}
		commands = append(commands, Command{Name: match[1], Command: "just " + match[1], Description: pending})
		pending = ""
	}
	return commands
}
