package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/prompts"
)

// Service manages the tool registry and execution.
type Service struct {
	repoRoot string
	tools    map[string]Tool
}

// NewService creates a new tool service with the given tools registered.
func NewService(repoRoot string, tools ...Tool) *Service {
	m := make(map[string]Tool)
	for _, tool := range tools {
		m[tool.Name()] = tool
	}
	return &Service{
		repoRoot: repoRoot,
		tools:    m,
	}
}

// NewDefaultService registers every built-in tool. An optional GitOpsPolicy
// controls the advanced git tool; without one, destructive actions stay off and
// main/master are protected.
func NewDefaultService(repoRoot string, repoSvc *repository.Service, policies ...GitOpsPolicy) *Service {
	gitClient := git.New(repoRoot)
	policy := DefaultGitOpsPolicy()
	if len(policies) > 0 {
		policy = policies[0]
	}
	return NewService(repoRoot,
		NewReadFile(repoRoot, repoSvc),
		NewWriteFile(repoRoot, repoSvc),
		NewListDir(repoRoot, repoSvc),
		NewGrep(repoRoot, repoSvc),
		NewGitStatus(gitClient),
		NewGitDiff(gitClient),
		NewGitLog(gitClient),
		NewGitBranches(gitClient),
		NewGitAdd(gitClient),
		NewGitCommit(gitClient),
		NewGitSwitch(gitClient),
		NewGitStash(gitClient),
		NewGitFetch(gitClient),
		NewGitPush(gitClient, policy),
		NewGitPull(gitClient),
		NewGitOps(gitClient, policy),
		NewReadme(repoRoot, repoSvc, gitClient, prompts.FS),
	)
}

// Declarations returns Gemini tool declarations for all registered tools.
func (s *Service) Declarations() []gemini.ToolDeclaration {
	var decls []gemini.ToolDeclaration
	for _, t := range s.tools {
		decls = append(decls, gemini.ToolDeclaration{
			Name:        t.Name(),
			Description: t.Description(),
			Parameters:  t.Schema(),
		})
	}
	sort.Slice(decls, func(i, j int) bool { return decls[i].Name < decls[j].Name })
	return decls
}

// Get returns a tool by name.
func (s *Service) Get(name string) (Tool, bool) {
	t, ok := s.tools[name]
	return t, ok
}

// Execute runs a tool by name with raw JSON arguments.
func (s *Service) Execute(ctx context.Context, name string, args json.RawMessage) (Result, error) {
	t, ok := s.tools[name]
	if !ok {
		return Result{}, fmt.Errorf("tool not found: %s", name)
	}
	return t.Run(ctx, args)
}
