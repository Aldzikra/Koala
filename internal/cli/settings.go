package cli

import (
	"os"
	"os/exec"

	"github.com/aldzikra/koala/internal/cli/app"
)

// settingsRunner runs the matching subcommand for an interactive settings
// flow, so choosing a provider looks the same inside and outside the chat.
func settingsRunner(application *app.App) func(string, string) (*exec.Cmd, error) {
	return func(kind, value string) (*exec.Cmd, error) {
		binary, err := os.Executable()
		if err != nil {
			return nil, err
		}
		args := []string{kind, "--config", application.Cfg.ConfigFile}
		if value != "" && kind != "auth" {
			args = append(args, "--", value)
		}
		return exec.Command(binary, args...), nil //nolint:gosec // re-runs this binary
	}
}
