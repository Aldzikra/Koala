package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/llm"
)

// GrepTool searches repository files with regular expressions.
type GrepTool struct {
	spec
	repoRoot string
	repoSvc  *repository.Service
}

// NewGrep constructs the grep tool.
func NewGrep(repoRoot string, repoSvc *repository.Service) *GrepTool {
	return &GrepTool{
		spec: spec{
			name:        "grep",
			description: "Search text in repository files using regular expressions",
			schema: &llm.Schema{
				Type:        llm.SchemaObject,
				Description: "Parameters for grep",
				Properties: map[string]*llm.Schema{
					"pattern":          {Type: llm.SchemaString, Description: "Regular expression pattern to search"},
					"case_insensitive": {Type: llm.SchemaBoolean, Description: "Case insensitive search"},
				},
				Required: []string{"pattern"},
			},
		},
		repoRoot: repoRoot,
		repoSvc:  repoSvc,
	}
}

// Run executes a grep search.
func (t *GrepTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	in, err := decodeArgs[struct {
		Pattern         string `json:"pattern"`
		CaseInsensitive bool   `json:"case_insensitive"`
	}](args)
	if err != nil {
		return Result{}, err
	}
	res, err := t.repoSvc.Grep(ctx, t.repoRoot, repository.GrepOptions{
		Pattern:         in.Pattern,
		CaseInsensitive: in.CaseInsensitive,
	})
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	var sb strings.Builder
	for _, m := range res.Matches {
		_, _ = fmt.Fprintf(&sb, "%s:%d: %s\n", m.Path, m.Line, m.Text)
	}
	return Result{Content: sb.String(), Truncated: res.Truncated}, nil
}
