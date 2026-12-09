package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/internal/provider"
	"github.com/aldzikra/koala/pkg/llm"
)

const checkTimeout = 20 * time.Second

// authOptions preselects answers; whatever is empty is asked.
type authOptions struct {
	provider string
	model    string
	baseURL  string
}

func newAuthCmd() *cobra.Command {
	var o authOptions
	withConfig := func(run func(*cobra.Command, *config.Config) error) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			return run(cmd, cfg)
		}
	}
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Connect an AI provider, or replace its API key",
		Long:  "Asks for a provider, API key and model, checks them, and saves them once for every project.",
		Args:  cobra.NoArgs,
		RunE: withConfig(func(cmd *cobra.Command, cfg *config.Config) error {
			o.provider, o.model = opts.provider, opts.model
			return connect(cmd.Context(), cfg, o)
		}),
	}
	cmd.Flags().StringVar(&o.baseURL, "base-url", "", "server address (Ollama and custom servers)")
	cmd.AddCommand(
		&cobra.Command{
			Use:   "status",
			Short: "Show connected providers",
			Args:  cobra.NoArgs,
			RunE: withConfig(func(_ *cobra.Command, cfg *config.Config) error {
				printAuthStatus(cfg)
				return nil
			}),
		},
		&cobra.Command{
			Use:   "remove",
			Short: "Remove the saved API key of the active provider (or --provider)",
			Args:  cobra.NoArgs,
			RunE: withConfig(func(_ *cobra.Command, cfg *config.Config) error {
				active := cfg.Active()
				if err := config.SetInFile(cfg.ConfigFile, config.ProviderKey(active.ID, "api_key"), ""); err != nil {
					return err
				}
				printSuccess(active.Name + " API key removed from " + cfg.ConfigFile)
				if active.KeyURL != "" {
					printSystem("It still works until you revoke it at " + active.KeyURL)
				}
				return nil
			}),
		},
	)
	return cmd
}

func printAuthStatus(cfg *config.Config) {
	for _, provider := range config.Providers {
		saved := cfg.Saved(provider.ID)
		configured := cfg.Configured(provider.ID)
		// A local server without a saved model was never set up.
		if !configured && provider.ID != cfg.Provider {
			continue
		}
		source := "key in " + cfg.ConfigFile
		switch {
		case config.KeyFromEnv(provider.ID) != "":
			source = "key from " + config.KeyFromEnv(provider.ID) + ", which overrides the saved one"
		case saved.APIKey == "" && provider.KeyOptional:
			source = "no key"
		case saved.APIKey == "":
			source = "API key not set; run: koala auth"
		}
		mark := "  "
		if provider.ID == cfg.Provider {
			mark = "> "
		}
		model := saved.Model
		if provider.ID == cfg.Provider {
			model = cfg.Active().Model
		}
		fmt.Println(mark + provider.Name + theme.Styles.Fur.Render("  "+model+" · "+source))
	}
}

// connect asks for a provider, key and model and saves them. A key the provider
// rejects is not saved, so a typo cannot replace a working one.
func connect(ctx context.Context, cfg *config.Config, o authOptions) error {
	interactive := isInteractive()
	provider, err := chooseProvider(cfg, &o, interactive)
	if err != nil {
		return err
	}
	saved := cfg.Saved(provider.ID)
	if err := chooseBaseURL(&o, provider, saved, interactive); err != nil {
		return err
	}
	key, err := chooseKey(ctx, provider)
	if err != nil {
		return err
	}
	return saveConnection(ctx, cfg, provider, o, key, saved, interactive)
}

// checkAndPickModel lists the models, lets the user choose, and tries the choice.
func checkAndPickModel(ctx context.Context, cfg *config.Config, model string, interactive bool) (string, error) {
	current := cfg.Active().Model
	client, err := provider.New(ctx, cfg)
	if err != nil {
		return "", err
	}
	listCtx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	models, listErr := client.Models(listCtx)
	if rejectsKey(listErr) {
		return "", fmt.Errorf("%s rejected this key, nothing was changed: %w", cfg.Active().Name, listErr)
	}
	if model == "" && !interactive {
		model = current
	}
	if model == "" {
		if listErr != nil {
			printSystem("Could not list models (" + render.Sanitize(listErr.Error()) + "); type a model name.")
		}
		if model, err = pickModel(models, current); err != nil {
			return "", err
		}
	}
	if model == "" {
		return "", errors.New("no model selected; pass --model")
	}

	cfg.ModelOverride = model
	if client, err = provider.New(ctx, cfg); err != nil {
		return "", err
	}
	// Some providers list models without checking the key, so ask for a word.
	pingCtx, cancelPing := context.WithTimeout(ctx, checkTimeout)
	defer cancelPing()
	_, err = client.Chat(pingCtx, llm.ChatRequest{
		Messages: []llm.Message{{Role: llm.RoleUser, Content: "Reply with: ok"}},
	})
	switch {
	case err == nil:
		printSuccess("key and model work")
	case rejectsKey(err):
		return "", fmt.Errorf("%s rejected this key, nothing was changed: %w", cfg.Active().Name, err)
	default:
		printSystem("Saved without a successful test: " + render.Sanitize(err.Error()))
	}
	return model, nil
}

func newProviderCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "provider [name]",
		Short: "Switch between AI providers",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			var id string
			if len(args) == 1 {
				id = args[0]
			} else if !isInteractive() {
				printAuthStatus(cfg)
				return nil
			} else if id, err = pickProvider("Switch provider", cfg); err != nil {
				return err
			}
			provider, ok := config.ProviderByID(id)
			if !ok {
				return unknownProvider(id)
			}
			if !cfg.Configured(id) {
				return connect(cmd.Context(), cfg, authOptions{provider: id})
			}
			if err := saveValues(cfg, [][2]string{{"provider", id}}); err != nil {
				return err
			}
			printSuccess(fmt.Sprintf("using %s with %s", provider.Name, cfg.Saved(id).Model))
			return nil
		},
	}
}

func newModelCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "model [name]",
		Short: "Choose the model of the active provider",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			active := cfg.Active()
			model, printed, err := resolveModel(cmd, cfg, active, args)
			if err != nil {
				return err
			}
			if printed {
				return nil
			}
			if err := saveValues(cfg, [][2]string{{config.ProviderKey(active.ID, "model"), model}}); err != nil {
				return err
			}
			printSuccess(fmt.Sprintf("using %s with %s", active.Name, render.Sanitize(model)))
			return nil
		},
	}
}

// resolveModel picks the requested model name, prints the current one when
// non-interactive, or prompts for a choice. printed reports that the current
// model was printed and the command is done.
func resolveModel(cmd *cobra.Command, cfg *config.Config, active config.ActiveProvider, args []string) (model string, printed bool, err error) {
	if len(args) == 1 {
		return args[0], false, nil
	}
	if !isInteractive() {
		fmt.Println(active.Model)
		return "", true, nil
	}

	client, err := provider.New(cmd.Context(), cfg)
	if err != nil {
		return "", false, err
	}
	listCtx, cancel := context.WithTimeout(cmd.Context(), checkTimeout)
	defer cancel()
	models, err := client.Models(listCtx)
	if err != nil {
		printSystem("Could not list models (" + render.Sanitize(err.Error()) + "); type a model name.")
	}
	model, err = pickModel(models, active.Model)
	if err != nil {
		return "", false, err
	}
	return model, false, nil
}

func pickProvider(title string, cfg *config.Config) (string, error) {
	var choices []choice
	for _, provider := range config.Providers {
		label := provider.Name
		if saved := cfg.Saved(provider.ID); cfg.Configured(provider.ID) {
			label += "  ✓ " + saved.Model
		}
		choices = append(choices, choice{provider.ID, label})
	}
	return pick(title, choices, cfg.Provider, false)
}

func pickModel(models []string, current string) (string, error) {
	sort.Strings(models)
	var choices []choice
	for _, model := range models {
		choices = append(choices, choice{model, model})
	}
	return pick("Choose a model", choices, current, true)
}

func saveValues(cfg *config.Config, values [][2]string) error {
	for _, value := range values {
		if err := config.SetInFile(cfg.ConfigFile, value[0], value[1]); err != nil {
			return err
		}
	}
	return nil
}

func unknownProvider(id string) error {
	var ids []string
	for _, provider := range config.Providers {
		ids = append(ids, provider.ID)
	}
	return fmt.Errorf("unknown provider %q (use one of: %s)", id, strings.Join(ids, ", "))
}

func rejectsKey(err error) bool {
	var apiErr *llm.Error
	return errors.As(err, &apiErr) &&
		(apiErr.StatusCode == 401 || apiErr.StatusCode == 403 || apiErr.StatusCode == 400 && mentionsKey(apiErr.Message))
}

func readSecret(ctx context.Context, provider config.Provider) (string, error) {
	if provider.KeyURL != "" {
		fmt.Fprintln(os.Stderr, theme.Styles.Fur.Render("Create a key at "+provider.KeyURL))
	}
	if !term.IsTerminal(os.Stdin.Fd()) {
		line, err := readLine(ctx)
		return strings.TrimSpace(line), err
	}
	note := "(hidden) "
	if provider.KeyOptional {
		note = "(hidden, enter for none) "
	}
	fmt.Fprint(os.Stderr, theme.Styles.EarBold.Render(provider.Name+" API key › ")+theme.Styles.Fur.Render(note))
	secret, err := term.ReadPassword(os.Stdin.Fd())
	fmt.Fprintln(os.Stderr)
	return strings.TrimSpace(string(secret)), err
}
