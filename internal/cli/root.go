package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/internal/cli/tui"
	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/internal/version"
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
			application, err := app.Build(cmd.Context(), cfg, opts.files...)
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
				if err := tui.Run(cmd.Context(), application, tui.Options{Settings: settingsRunner(application)}); err != nil {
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

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the Koala version",
		Args:  cobra.NoArgs,
		Run: func(_ *cobra.Command, _ []string) {
			fmt.Printf("koala %s\n", version.Version)
		},
	}
}

func newConfigCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "config [show|get|set]",
		Short: "Show or update Koala configuration",
		Long:  "Without arguments, prints the effective configuration with secrets redacted.",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return showConfig(cmd)
			}
			switch args[0] {
			case "show":
				if len(args) != 1 {
					return fmt.Errorf("usage: koala config show")
				}
				return showConfig(cmd)
			case "get":
				if len(args) != 2 {
					return fmt.Errorf("usage: koala config get <key>")
				}
				return getConfig(cmd, args[1])
			case "set":
				if len(args) != 3 {
					return fmt.Errorf("usage: koala config set <key> <value>")
				}
				return setConfig(cmd, args[1], args[2])
			default:
				return fmt.Errorf("unknown config command %q (use show, get, or set)", args[0])
			}
		},
	}
}

func showConfig(cmd *cobra.Command) error {
	cfg, err := loadConfig(cmd)
	if err != nil {
		return err
	}
	out, err := cfg.JSON()
	if err != nil {
		return err
	}
	fmt.Println(out)
	if isTerminal() {
		printSystem("config file: " + cfg.ConfigFile)
	}
	return nil
}

func getConfig(cmd *cobra.Command, key string) error {
	if !config.IsKnownKey(key) {
		return fmt.Errorf("unknown config key %q", key)
	}
	cfg, err := loadConfig(cmd)
	if err != nil {
		return err
	}
	value, ok := cfg.Value(key)
	if !ok {
		return fmt.Errorf("unknown config key %q", key)
	}
	fmt.Println(value)
	return nil
}

func setConfig(cmd *cobra.Command, key, value string) error {
	if !config.IsKnownKey(key) {
		return fmt.Errorf("unknown config key %q", key)
	}
	path := opts.configPath
	if path == "" {
		path = config.DefaultPath()
	}
	if err := config.SetInFile(path, key, value); err != nil {
		return err
	}
	printSuccess(fmt.Sprintf("set %s in %s", key, path))
	return nil
}

// Execute runs the koala command line.
func Execute() error { return newRootCmd().Execute() }

// PrintError writes a redacted error to stderr.
func PrintError(message string) { printError(message) }
