// workflow_template.go loads and fills the embedded workflow skeletons.
package tool

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"go.yaml.in/yaml/v3"
)

func loadWorkflowTemplate(fsys fs.FS, language, version string) (*stackTemplate, error) {
	if fsys == nil {
		return nil, errors.New("template filesystem is not configured")
	}
	data, err := fs.ReadFile(fsys, path.Join("workflows", language+".yml"))
	if err != nil {
		return nil, fmt.Errorf("read %s workflow template: %w", language, err)
	}
	var template stackTemplate
	if err := yaml.Unmarshal(data, &template); err != nil {
		return nil, fmt.Errorf("parse %s workflow template: %w", language, err)
	}
	if len(template.Setup) == 0 {
		return nil, fmt.Errorf("%s workflow template has no setup steps", language)
	}
	template.Setup = substituteTemplate(template.Setup, version)
	template.Release = substituteTemplate(template.Release, version)
	return &template, nil
}

func substituteTemplate(steps []map[string]any, version string) []map[string]any {
	for _, step := range steps {
		for key, value := range step {
			step[key] = substituteTemplateValue(value, version)
		}
	}
	return steps
}

func substituteTemplateValue(value any, version string) any {
	switch typed := value.(type) {
	case string:
		return strings.ReplaceAll(typed, "{{version}}", version)
	case map[string]any:
		for key, item := range typed {
			typed[key] = substituteTemplateValue(item, version)
		}
		return typed
	case []any:
		for i, item := range typed {
			typed[i] = substituteTemplateValue(item, version)
		}
		return typed
	default:
		return value
	}
}

func workflowVersion(language, raw string) string {
	switch language {
	case "go":
		if version := workflowVersionRE.FindString(raw); version != "" {
			return version
		}
		return "stable"
	case "node":
		if version := workflowVersionRE.FindString(raw); version != "" {
			return version
		}
		return "lts/*"
	case "python":
		if version := workflowVersionRE.FindString(raw); version != "" {
			return version
		}
		return "3.x"
	default:
		return "stable"
	}
}

func yamlValue(value string) string {
	data, err := yaml.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%q", value)
	}
	return strings.TrimSpace(string(data))
}
