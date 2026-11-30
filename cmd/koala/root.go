package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/internal/version"
	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/logger"
)

type globalOptions struct {
	configPath string
	apiKey     string
	model      string
	logLevel   string
	repoRoot   string
}

var opts globalOptions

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
			if len(args) > 0 {
				return runOnce(cmd.Context(), cfg, strings.Join(args, " "))
			}
			return runREPL(cmd.Context(), cfg)
		},
	}
	cmd.SetVersionTemplate("koala {{.Version}}\n")

	flags := cmd.PersistentFlags()
	flags.StringVar(&opts.configPath, "config", "", "path to config file (default ~/.koala/config.yaml)")
	flags.StringVar(&opts.apiKey, "api-key", "", "Gemini API key")
	flags.StringVar(&opts.model, "model", "", "Gemini model")
	flags.StringVar(&opts.logLevel, "log-level", "", "log level (debug, info, warn, error)")
	flags.StringVar(&opts.repoRoot, "repo-root", "", "repository root used as chat context")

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

func buildService(ctx context.Context, cfg *config.Config) (*assistant.Service, error) {
	if err := cfg.ValidateForChat(); err != nil {
		return nil, err
	}
	log := logger.New(cfg.Log.Level, cfg.Log.Format)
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
		return nil, err
	}
	return assistant.NewService(
		client,
		assistant.NewMemoryHistory(),
		assistant.Options{Model: cfg.Gemini.Model},
		log,
	), nil
}
