package cli

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/internal/prompt"
	"github.com/aldzikra/koala/internal/provider"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/internal/session"
	"github.com/aldzikra/koala/internal/tool"
	"github.com/aldzikra/koala/internal/version"
	"github.com/aldzikra/koala/pkg/logger"
)

type globalOptions struct {
	configPath      string
	provider        string
	apiKey          string
	model           string
	logLevel        string
	repoRoot        string
	continueSession bool
	files           []string
	layout          string
}

var opts globalOptions

// app bundles the long-lived dependencies of one CLI invocation.
type app struct {
	// Cfg and Confirms are exported so tests can build a bare App.
	Cfg       *config.Config
	assistant *assistant.Service
	sessions  *session.Service
	db        *sql.DB
	files     []string
	repoRoot  string
	Confirms  chan confirmRequest
	provider  *provider.Switch
	repo      *repository.Service
	tools     *tool.Service
}

// confirmRequest asks the UI goroutine to approve a tool call.
type confirmRequest struct {
	tool  string
	args  json.RawMessage
	reply chan bool
	slash string // the command that asked, when it was not the model
}

// Close releases the database handle.
func (a *app) Close() error {
	if a == nil || a.db == nil {
		return nil
	}
	return a.db.Close()
}

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "koala [message]",
		Short:         "Koala — AI Git assistant in your terminal",
		Long:          "Koala chats with the AI provider of your choice. Run without arguments for an interactive session.",
		Args:          cobra.ArbitraryArgs,
		Version:       version.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			if !cfg.Ready() && isInteractive() {
				printSystem("Welcome to Koala. Connect an AI provider; you only need to do this once.")
				if err := connect(cmd.Context(), cfg, authOptions{provider: opts.provider, model: opts.model}); err != nil {
					return err
				}
				if cfg, err = loadConfig(cmd); err != nil {
					return err
				}
			}
			application, err := buildApp(cmd.Context(), cfg)
			if err != nil {
				return err
			}
			defer func() { _ = application.Close() }()

			if len(args) > 0 {
				return runOnce(cmd.Context(), application, strings.Join(args, " "))
			}
			if !isInteractive() && strings.EqualFold(cfg.UI.Layout, "split") {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), theme.Styles.Fur.Render("split layout needs a terminal; using inline"))
			}
			if isInteractive() {
				clearTerminal()
				if err := runTUI(cmd.Context(), application); err != nil {
					return err
				}
				printSystem("bye ʕ•ᴥ•ʔ")
				return nil
			}
			return runREPL(cmd.Context(), application)
		},
	}
	cmd.SetVersionTemplate("koala {{.Version}}\n")

	flags := cmd.PersistentFlags()
	flags.StringVar(&opts.configPath, "config", "", "path to config file (default ~/.koala/config.yaml)")
	flags.StringVar(&opts.apiKey, "api-key", "", "API key for this run only")
	flags.StringVar(&opts.provider, "provider", "", "AI provider for this run")
	flags.StringVar(&opts.model, "model", "", "model for this run")
	flags.StringVar(&opts.logLevel, "log-level", "", "log level (debug, info, warn, error)")
	flags.StringVar(&opts.repoRoot, "repo-root", "", "repository root used as chat context")
	flags.BoolVar(&opts.continueSession, "continue", false, "resume the active session for this repository")
	flags.StringArrayVar(&opts.files, "file", nil, "repository-relative file to include as context (repeatable)")
	flags.StringVar(&opts.layout, "layout", "", "interface layout: auto, split, or inline")

	cmd.AddCommand(newAuthCmd(), newProviderCmd(), newModelCmd(), newConfigCmd(), newVersionCmd(), newCommitCmd(), newPushCmd(), newPullCmd())
	return cmd
}

func loadConfig(cmd *cobra.Command) (*config.Config, error) {
	overrides := make(map[string]string)
	for flagName, key := range map[string]string{
		"provider":  "provider",
		"api-key":   "api_key",
		"model":     "model",
		"log-level": "log.level",
		"repo-root": "repo_root",
		"layout":    "ui.layout",
	} {
		if f := cmd.Flags().Lookup(flagName); f != nil && f.Changed {
			overrides[key] = f.Value.String()
		}
	}
	cfg, err := config.Load(config.Options{ConfigPath: opts.configPath, Flags: overrides})
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	return cfg, nil
}

func buildApp(ctx context.Context, cfg *config.Config) (*app, error) {
	if err := cfg.ValidateForChat(); err != nil {
		return nil, err
	}

	log := logger.New(cfg.Log.Level, cfg.Log.Format)

	db, err := session.Open(cfg.DB.Path)
	if err != nil {
		return nil, err
	}

	promptSvc, err := prompt.NewService(cfg.Prompts.Dir)
	if err != nil {
		_ = db.Close()
		return nil, err
	}

	client, err := provider.New(ctx, cfg)
	if err != nil {
		_ = db.Close()
		return nil, err
	}

	repoRoot := resolveRepoRoot(cfg)
	repoSvc := repository.NewService(repository.Options{})
	toolSvc := tool.NewDefaultService(repoRoot, repoSvc, tool.GitOpsPolicy{
		AllowDestructive:  cfg.Git.AllowDestructive,
		ProtectedBranches: cfg.Git.ProtectedBranches,
	})
	setProtectedBranches(cfg.Git.ProtectedBranches)

	clientSwitch := provider.NewSwitch(client)
	confirms := make(chan confirmRequest)
	sessionSvc := session.NewService(session.NewRepository(db))
	assistantSvc := assistant.NewService(
		clientSwitch,
		sessionSvc,
		promptSvc,
		repoSvc,
		assistant.Options{
			Tools:    toolSvc,
			ToolRoot: repoRoot,
			ConfirmationPrompt: func(ctx context.Context, toolName string, args json.RawMessage) bool {
				return askUser(ctx, confirms, confirmRequest{tool: toolName, args: args})
			},
		},
		log,
	)

	return &app{
		Cfg:       cfg,
		assistant: assistantSvc,
		sessions:  sessionSvc,
		db:        db,
		repoRoot:  repoRoot,
		Confirms:  confirms,
		repo:      repoSvc,
		tools:     toolSvc,
		provider:  clientSwitch,
		files:     append([]string(nil), opts.files...),
	}, nil
}

// askUser hands a permission request to the UI and waits for the answer.
func askUser(ctx context.Context, confirms chan<- confirmRequest, req confirmRequest) bool {
	req.reply = make(chan bool, 1)
	select {
	case confirms <- req:
	case <-ctx.Done():
		return false
	}
	select {
	case ok := <-req.reply:
		return ok
	case <-ctx.Done():
		return false
	}
}

func resolveRepoRoot(cfg *config.Config) string {
	root := cfg.RepoRoot
	if root == "" {
		root, _ = os.Getwd()
	}
	if abs, err := filepath.Abs(root); err == nil {
		return abs
	}
	return root
}

// reload picks up a provider, key or model saved by a subcommand. One-run flags
// no longer apply: the user has just chosen something else.
func (a *app) reload(ctx context.Context) error {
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
	a.provider.Set(client)
	a.Cfg = cfg
	return nil
}
