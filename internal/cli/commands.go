package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/internal/version"
)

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

// readmeMessage builds the agent prompt for the /readme slash command.
func readmeMessage(template string) string {
	template = strings.TrimSpace(template)
	if template == "" {
		template = "default"
	}
	return fmt.Sprintf("Generate a README.md for this repository: call readme_generate with mode=scan, then write it with mode=write following the template %s.", template)
}
