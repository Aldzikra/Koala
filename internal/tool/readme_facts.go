package tool

import (
	"encoding/json"
	"fmt"
	"strings"
)

func marshalFacts(facts ProjectFacts) ([]byte, error) {
	data, err := json.MarshalIndent(facts, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode project facts: %w", err)
	}
	for len(data) > readmeMaxFactsBytes {
		switch {
		case lineCount(facts.Tree) > 8:
			facts.Tree = halveTree(facts.Tree)
		case len(facts.Docs) > 0:
			facts.Docs = facts.Docs[:len(facts.Docs)-1]
		case len(facts.CI) > 0:
			facts.CI = facts.CI[:len(facts.CI)-1]
		case len(facts.Commands) > 0:
			facts.Commands = facts.Commands[:len(facts.Commands)-1]
		case len(facts.EnvVars) > 0:
			facts.EnvVars = facts.EnvVars[:len(facts.EnvVars)-1]
		case len(facts.Routes) > 0:
			facts.Routes = facts.Routes[:len(facts.Routes)-1]
		case len(facts.ConfigFiles) > 0:
			facts.ConfigFiles = facts.ConfigFiles[:len(facts.ConfigFiles)-1]
		default:
			return data, nil
		}
		data, err = json.MarshalIndent(facts, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("encode project facts: %w", err)
		}
	}
	return data, nil
}

func lineCount(text string) int {
	if strings.TrimSpace(text) == "" {
		return 0
	}
	return strings.Count(text, "\n") + 1
}

func halveTree(tree string) string {
	lines := strings.Split(tree, "\n")
	if len(lines) <= 8 {
		return tree
	}
	keep := len(lines) / 2
	return strings.Join(lines[:keep], "\n") + "\n… (tree truncated)"
}
