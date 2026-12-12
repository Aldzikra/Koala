// Package app wires the long-lived dependencies of one CLI invocation.
package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/codeinspect"
	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/internal/journal"
	"github.com/aldzikra/koala/internal/prompt"
	"github.com/aldzikra/koala/internal/provider"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/internal/session"
	"github.com/aldzikra/koala/internal/tool"
	"github.com/aldzikra/koala/pkg/gh"
	"github.com/aldzikra/koala/pkg/logger"
)

// App bundles the long-lived dependencies of one CLI invocation.
type App struct {
	Cfg       *config.Config
	Assistant *assistant.Service
	Sessions  *session.Service
	DB        *sql.DB
	Files     []string
	RepoRoot  string
	Confirms  chan ConfirmRequest
	Provider  *provider.Switch
	Repo      *repository.Service
	Tools     *tool.Service
	Journal   *journal.Service
	GitHub    *gh.Client

	// watch holds the active repository watcher mode; see WatchMode.
	watch atomic.Int32
	log   *slog.Logger
	// forcePoll lets tests exercise the polling fallback.
	forcePoll bool
}

// Close releases the database handle.
func (a *App) Close() error {
	if a == nil || a.DB == nil {
		return nil
	}
	return a.DB.Close()
}

// Build wires the CLI services from cfg.
func Build(ctx context.Context, cfg *config.Config, files ...string) (*App, error) {
	if err := cfg.ValidateForChat(); err != nil {
		return nil, err
	}

	log := logger.New(cfg.Log.Level, cfg.Log.Format)
	db, err := session.Open(cfg.DB.Path)
	if err != nil {
		return nil, err
	}

	application, err := buildApp(ctx, cfg, db, log, files)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return application, nil
}

func buildApp(ctx context.Context, cfg *config.Config, db *sql.DB, log *slog.Logger, files []string) (*App, error) {
	promptSvc, err := prompt.NewService(cfg.Prompts.Dir)
	if err != nil {
		return nil, err
	}
	client, err := provider.New(ctx, cfg)
	if err != nil {
		return nil, err
	}

	repoRoot := ResolveRepoRoot(cfg)
	repoSvc := repository.NewService(repository.Options{})
	sessionSvc := session.NewService(session.NewRepository(db))
	journalSvc := newJournal(db, sessionSvc)
	gitHubClient, toolSvc := buildTools(cfg, repoRoot, repoSvc, journalSvc)
	render.SetProtectedBranches(cfg.Git.ProtectedBranches)

	clientSwitch := provider.NewSwitch(client)
	confirms := make(chan ConfirmRequest)
	assistantSvc := assistant.NewService(
		clientSwitch,
		sessionSvc,
		promptSvc,
		repoSvc,
		assistant.Options{
			Tools:    toolSvc,
			ToolRoot: repoRoot,
			ConfirmationPrompt: func(ctx context.Context, toolName string, args json.RawMessage) bool {
				return AskUser(ctx, confirms, ConfirmRequest{Tool: toolName, Args: args})
			},
		},
		log,
	)

	return &App{
		Cfg:       cfg,
		Assistant: assistantSvc,
		Sessions:  sessionSvc,
		DB:        db,
		RepoRoot:  repoRoot,
		Confirms:  confirms,
		Repo:      repoSvc,
		Tools:     toolSvc,
		Journal:   journalSvc,
		Provider:  clientSwitch,
		GitHub:    gitHubClient,
		Files:     append([]string(nil), files...),
		log:       log,
	}, nil
}

// buildTools assembles the tool service and its GitHub client from config.
func buildTools(cfg *config.Config, repoRoot string, repoSvc *repository.Service, log *journal.Service) (*gh.Client, *tool.Service) {
	gitHubClient, gitHubCfg := gitHubToolConfig(cfg, repoRoot)
	toolSvc := tool.NewDefaultServiceWithConfig(repoRoot, repoSvc, tool.Config{
		GitOps: tool.GitOpsPolicy{
			AllowDestructive:  cfg.Git.AllowDestructive,
			ProtectedBranches: cfg.Git.ProtectedBranches,
		},
		GitHub:          gitHubCfg,
		Journal:         log,
		ReviewSignature: cfg.Review.Signature,
		Security:        tool.SecurityConfig{AllowPaths: cfg.Security.AllowPaths},
		Refactor: tool.RefactorConfig{Limits: codeinspect.Limits{
			File:       cfg.Refactor.Limits.File,
			Function:   cfg.Refactor.Limits.Function,
			Complexity: cfg.Refactor.Limits.Complexity,
			Nesting:    cfg.Refactor.Limits.Nesting,
			Params:     cfg.Refactor.Limits.Params,
		}},
		Checks: tool.ChecksConfig{
			Test: cfg.Checks.Test, Lint: cfg.Checks.Lint, Build: cfg.Checks.Build,
			Timeout: cfg.Checks.Timeout,
		},
	})
	return gitHubClient, toolSvc
}

// gitHubToolConfig maps GitHub settings onto the tool registry and returns the
// shared client the TUI polls with. A disabled integration leaves it nil.
func gitHubToolConfig(cfg *config.Config, repoRoot string) (*gh.Client, tool.GitHubConfig) {
	gitHubCfg := tool.GitHubConfig{
		DefaultMerge:        cfg.GitHub.DefaultMerge,
		RequireConfirmMerge: cfg.GitHub.RequireConfirmMerge,
		ProtectedBranches:   cfg.Git.ProtectedBranches,
		Timeout:             cfg.GitHub.Timeout,
	}
	if !cfg.GitHub.Enabled {
		return nil, gitHubCfg
	}
	client := gh.New(repoRoot).WithTimeout(cfg.GitHub.Timeout)
	gitHubCfg.Client = client
	return client, gitHubCfg
}

// ResolveRepoRoot returns the absolute repository root used as chat context.
func ResolveRepoRoot(cfg *config.Config) string {
	root := cfg.RepoRoot
	if root == "" {
		root, _ = os.Getwd()
	}
	if abs, err := filepath.Abs(root); err == nil {
		return abs
	}
	return root
}

// Reload picks up a provider, key or model saved by a subcommand. One-run flags
// no longer apply: the user has just chosen something else.
func (a *App) Reload(ctx context.Context) error {
	cfg, err := config.Load(config.Options{
		ConfigPath: a.Cfg.ConfigFile,
		Flags:      map[string]string{"repo_root": a.Cfg.RepoRoot, "log.level": a.Cfg.Log.Level},
	})
	if err != nil {
		return err
	}
	if err := cfg.ValidateForChat(); err != nil {
		return err
	}
	client, err := provider.New(ctx, cfg)
	if err != nil {
		return err
	}
	a.Provider.Set(client)
	a.Cfg = cfg
	return nil
}
