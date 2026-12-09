package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/aldzikra/koala/internal/projectscan"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
)

// ProjectFacts and its supporting types stay aliases so the tool package API
// remains stable while the scanner lives in projectscan.

// ProjectFacts describes the deterministic repository facts used for README generation.
type ProjectFacts = projectscan.Facts

// LangVersion records a language version requirement.
type LangVersion = projectscan.LangVersion

// Dependency describes a project dependency.
type Dependency = projectscan.Dependency

// Command describes a project command.
type Command = projectscan.Command

// EnvVar describes an environment variable the project reads.
type EnvVar = projectscan.EnvVar

// Route describes an HTTP route exposed by the project.
type Route = projectscan.Route

// TestInfo describes the project test setup.
type TestInfo = projectscan.TestInfo

// AssetInfo describes a project asset directory or file.
type AssetInfo = projectscan.AssetInfo

// LicenseInfo describes the project license.
type LicenseInfo = projectscan.LicenseInfo

// ExistingReadme captures the current README content.
type ExistingReadme = projectscan.ExistingReadme

// ReadmeTool scans a repository deterministically and writes the README the
// model composed from those facts.
type ReadmeTool struct {
	spec
	repoRoot  string
	repoSvc   *repository.Service
	gitClient *git.Client
	templates fs.FS
}

// NewReadme creates the README generator.
func NewReadme(repoRoot string, repoSvc *repository.Service, gitClient *git.Client, templates fs.FS) *ReadmeTool {
	return &ReadmeTool{
		spec: spec{
			name:        "readme_generate",
			description: "Scan the repository for project facts, then write a README.md from a template (write requires confirmation)",
			confirm:     true,
			schema: &llm.Schema{
				Type: llm.SchemaObject,
				Properties: map[string]*llm.Schema{
					"mode": {
						Type:        llm.SchemaString,
						Enum:        []string{"scan", "write"},
						Description: "scan returns ProjectFacts; write saves the README",
					},
					"template": {
						Type:        llm.SchemaString,
						Description: "Template name under prompts/readme without .md (default \"default\")",
					},
					"content": {
						Type:        llm.SchemaString,
						Description: "Complete README content (mode=write)",
					},
					"output_path": {
						Type:        llm.SchemaString,
						Description: "Repository-relative .md path (default README.md)",
					},
					"preserve_custom": {
						Type:        llm.SchemaBoolean,
						Description: "Keep koala:keep blocks from the old README (default true)",
					},
				},
				Required: []string{"mode"},
			},
		},
		repoRoot:  repoRoot,
		repoSvc:   repoSvc,
		gitClient: gitClient,
		templates: templates,
	}
}

// NeedsConfirmation reports whether writing the README needs approval.
func (t *ReadmeTool) NeedsConfirmation(raw json.RawMessage) bool {
	in, err := decodeArgs[readmeArgs](raw)
	if err != nil {
		return true
	}
	return strings.TrimSpace(in.Mode) != "scan"
}

type readmeArgs struct {
	Mode           string `json:"mode"`
	Template       string `json:"template"`
	Content        string `json:"content"`
	OutputPath     string `json:"output_path"`
	PreserveCustom *bool  `json:"preserve_custom"`
}

// Run scans or writes the README.
func (t *ReadmeTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	in, err := decodeArgs[readmeArgs](raw)
	if err != nil {
		return Result{}, err
	}
	switch strings.TrimSpace(in.Mode) {
	case "scan":
		return t.scan(ctx, in)
	case "write":
		return t.write(ctx, in)
	case "":
		return Result{Error: "mode is required (scan or write)"}, nil
	default:
		return Result{Error: fmt.Sprintf("unknown mode %q (use scan or write)", in.Mode)}, nil
	}
}

const readmeMaxFactsBytes = 100 << 10

func (t *ReadmeTool) scan(ctx context.Context, in readmeArgs) (Result, error) {
	if t.repoSvc == nil {
		return Result{Error: "repository service is not configured"}, nil
	}
	facts, err := projectscan.Scan(ctx, newReadmeSource(t.repoRoot, t.repoSvc, t.gitClient))
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	data, err := marshalFacts(facts)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}

	templateName := strings.TrimSpace(in.Template)
	if templateName == "" {
		templateName = "default"
	}
	templateName = strings.TrimSuffix(templateName, ".md")
	if templateName == "" || strings.Contains(templateName, "/") || strings.Contains(templateName, `\`) || strings.Contains(templateName, "..") {
		return Result{Error: "invalid template name"}, nil
	}
	if t.templates == nil {
		return Result{Error: "template filesystem is not configured"}, nil
	}
	template, err := fs.ReadFile(t.templates, path.Join("readme", templateName+".md"))
	if err != nil {
		return Result{Error: fmt.Sprintf("template %q not found: %v", templateName, err)}, nil
	}
	content := string(data) + "\n\nWrite the README using this template:\n\n" + string(template)
	return Result{Content: content}, nil
}

func (t *ReadmeTool) write(ctx context.Context, in readmeArgs) (Result, error) {
	if t.repoSvc == nil {
		return Result{Error: "repository service is not configured"}, nil
	}
	outputPath := strings.TrimSpace(in.OutputPath)
	if outputPath == "" {
		outputPath = "README.md"
	}
	if !strings.HasSuffix(strings.ToLower(outputPath), ".md") {
		return Result{Error: "output_path must end with .md"}, nil
	}
	content := in.Content
	if strings.TrimSpace(content) == "" {
		return Result{Error: "content is required for mode=write"}, nil
	}
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, `<p align="center">`) &&
		!strings.HasPrefix(trimmed, "<h1") &&
		!strings.HasPrefix(trimmed, "# ") {
		return Result{Error: `content must start with <p align="center">, <h1, or "# "`}, nil
	}

	oldContent := ""
	old, err := t.repoSvc.ReadFile(ctx, t.repoRoot, outputPath)
	switch {
	case err == nil:
		oldContent = old.Content
	case errors.Is(err, os.ErrNotExist):
		// A new README is allowed.
	default:
		return Result{Error: err.Error()}, nil
	}

	preserve := true
	if in.PreserveCustom != nil {
		preserve = *in.PreserveCustom
	}
	if preserve {
		content = projectscan.RestoreKeepBlocks(oldContent, content)
	}

	res, err := writeRepoFile(ctx, t.repoSvc, t.repoRoot, outputPath, content)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	headings := projectscan.Headings(content)
	var sb strings.Builder
	_, _ = fmt.Fprintf(&sb, "wrote %s (%d lines, %d bytes, created: %v)\n", res.Path, lineCount(content), res.Bytes, res.Created)
	if len(headings) == 0 {
		sb.WriteString("headings: none\n")
	} else {
		sb.WriteString("headings:\n")
		for _, heading := range headings {
			sb.WriteString("  " + heading + "\n")
		}
	}
	return truncated(sb.String()), nil
}
