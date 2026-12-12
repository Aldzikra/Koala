package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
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
// main/master are protected. GitHub support is enabled against the local gh CLI.
func NewDefaultService(repoRoot string, repoSvc *repository.Service, policies ...GitOpsPolicy) *Service {
	policy := DefaultGitOpsPolicy()
	if len(policies) > 0 {
		policy = policies[0]
	}
	return NewDefaultServiceWithConfig(repoRoot, repoSvc, Config{
		GitOps: policy,
		GitHub: DefaultGitHubConfig(repoRoot),
	})
}

// NewDefaultServiceWithConfig registers every built-in tool using cfg. A nil
// GitHub client disables github_ops.
func NewDefaultServiceWithConfig(repoRoot string, repoSvc *repository.Service, cfg Config) *Service {
	gitClient := git.New(repoRoot)
	policy := cfg.GitOps
	if policy.ProtectedBranches == nil {
		policy.ProtectedBranches = DefaultGitOpsPolicy().ProtectedBranches
	}
	changes := NewChangeStore()
	checks := NewRunChecks(repoRoot, repoSvc, cfg.Checks, changes)
	tools := []Tool{
		NewReadFile(repoRoot, repoSvc),
		NewWriteFile(repoRoot, repoSvc),
		NewListDir(repoRoot, repoSvc),
		NewGrep(repoRoot, repoSvc),
		NewCodeInspect(repoRoot, repoSvc, cfg.Refactor.Limits),
		NewEditFile(repoRoot, repoSvc, changes),
		NewApplyChanges(repoRoot, repoSvc, changes),
		checks,
		NewConflictResolve(repoRoot, repoSvc, changes, checks, cfg.Refactor.Limits, cfg.Security.AllowPaths),
		NewDocsGenerate(repoRoot, repoSvc, changes, cfg.Refactor.Limits),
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
		NewGitOps(gitClient, policy, cfg.Journal),
		NewReadme(repoRoot, repoSvc, gitClient, prompts.FS),
		NewWorkflowGenerate(repoRoot, repoSvc, gitClient, prompts.FS),
		NewSecurityCheck(repoRoot, repoSvc, gitClient, cfg.Security.AllowPaths),
	}
	if cfg.GitHub.Client != nil {
		client := cfg.GitHub.Client.WithTimeout(cfg.GitHub.Timeout)
		tools = append(tools, NewGitHubOps(client, gitClient, GitHubOptions{
			DefaultMerge:        cfg.GitHub.DefaultMerge,
			RequireConfirmMerge: cfg.GitHub.RequireConfirmMerge,
			ProtectedBranches:   cfg.GitHub.ProtectedBranches,
		}), NewPRReview(client, gitClient, cfg.Refactor.Limits, cfg.ReviewSignature))
	}
	guard := &commitGuard{client: gitClient, repoSvc: repoSvc, root: repoRoot, allow: cfg.Security.AllowPaths}
	if cfg.Journal != nil {
		repo := journalRepo{root: repoRoot, repoSvc: repoSvc, client: gitClient}
		rec := &recorder{repo: repo, journal: cfg.Journal, store: changes}
		tools = append(rec.wrap(tools), newUndo(repo, cfg.Journal, cfg.Security.AllowPaths))
	}
	conflicts := newConflictGuard(repoRoot, repoSvc, changes)
	return NewService(repoRoot, guard.wrap(conflicts.wrap(tools))...)
}

// Declarations returns Gemini tool declarations for all registered tools.
func (s *Service) Declarations() []llm.ToolDeclaration {
	var decls []llm.ToolDeclaration
	for _, t := range s.tools {
		decls = append(decls, llm.ToolDeclaration{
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
