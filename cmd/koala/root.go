package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/internal/prompt"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/internal/session"
	"github.com/aldzikra/koala/internal/version"
	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/logger"
)

type globalOptions struct {
	configPath      string
	apiKey          string
	model           string
	logLevel        string
	repoRoot        string
	continueSession bool
	files           []string
}

var opts globalOptions

// app bundles the long-lived dependencies of one CLI invocation.
type app struct {
	cfg       *config.Config
	assistant *assistant.Service
	sessions  *session.Service
	db        *sql.DB
	files     []string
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
		Short:         "Koala — AI coding assistant in your terminal",
		Long:          "Koala chats with Google Gemini from your terminal. Run without arguments for an interactive session.",
		Args:          cobra.ArbitraryArgs,
		Version:       version.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			application, err := buildApp(cmd.Context(), cfg)
			if err != nil {
				return err
			}
			defer func() { _ = application.Close() }()

			if len(args) > 0 {
				return runOnce(cmd.Context(), application, strings.Join(args, " "))
			}
			return runREPL(cmd.Context(), application)
		},
	}
	cmd.SetVersionTemplate("koala {{.Version}}\n")

	flags := cmd.PersistentFlags()
	flags.StringVar(&opts.configPath, "config", "", "path to config file (default ~/.koala/config.yaml)")
	flags.StringVar(&opts.apiKey, "api-key", "", "Gemini API key")
	flags.StringVar(&opts.model, "model", "", "Gemini model")
	flags.StringVar(&opts.logLevel, "log-level", "", "log level (debug, info, warn, error)")
	flags.StringVar(&opts.repoRoot, "repo-root", "", "repository root used as chat context")
	flags.BoolVar(&opts.continueSession, "continue", false, "resume the active session for this repository")
	flags.StringArrayVar(&opts.files, "file", nil, "repository-relative file to include as context (repeatable)")

	cmd.AddCommand(newConfigCmd(), newVersionCmd())
	return cmd
}

func loadConfig(cmd *cobra.Command) (*config.Config, error) {
	overrides := make(map[string]string)
	for flagName, key := range map[string]string{
		"api-key":   "gemini.api_key",
		"model":     "gemini.model",
		"log-level": "log.level",
		"repo-root": "repo_root",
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

	client, err := gemini.NewClient(ctx, gemini.Config{
		APIKey:          cfg.Gemini.APIKey,
		Model:           cfg.Gemini.Model,
		BaseURL:         cfg.Gemini.BaseURL,
		Timeout:         cfg.Gemini.Timeout,
		MaxRetries:      cfg.Gemini.MaxRetries,
		Temperature:     cfg.Gemini.Temperature,
		MaxOutputTokens: cfg.Gemini.MaxOutputTokens,
	})
	if err != nil {
		_ = db.Close()
		return nil, err
	}

	sessionSvc := session.NewService(session.NewRepository(db))
	assistantSvc := assistant.NewService(
		client,
		sessionSvc,
		promptSvc,
		repository.NewService(repository.Options{}),
		assistant.Options{Model: cfg.Gemini.Model},
		log,
	)

	return &app{
		cfg:       cfg,
		assistant: assistantSvc,
		sessions:  sessionSvc,
		db:        db,
		files:     append([]string(nil), opts.files...),
	}, nil
}
