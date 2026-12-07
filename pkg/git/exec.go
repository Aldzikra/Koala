// exec.go runs whitelisted git commands and maps their failures to typed
// errors.
package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func (c *Client) run(ctx context.Context, args ...string) (string, string, error) {
	return c.runInput(ctx, "", args...)
}

// runInput runs git with optional stdin. Arguments are validated exactly like
// run so patch input cannot bypass the subcommand whitelist.
func (c *Client) runInput(ctx context.Context, input string, args ...string) (string, string, error) {
	if len(args) == 0 {
		return "", "", fmt.Errorf("%w: empty subcommand", ErrInvalidSubcommand)
	}
	subcmd := args[0]
	if !whitelistedSubcommands[subcmd] {
		return "", "", fmt.Errorf("%w: %s", ErrInvalidSubcommand, subcmd)
	}

	// Reject force flags
	for _, arg := range args {
		if arg == "--force" || arg == "-f" || strings.HasPrefix(arg, "--force=") || strings.HasPrefix(arg, "--force-with-lease") {
			return "", "", fmt.Errorf("%w: force flag not allowed", ErrForbidden)
		}
	}

	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // git subcommand execution with whitelisted subcommands and args slice
	cmd.Dir = c.repoRoot
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "LC_ALL=C")
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	outStr := stdout.String()
	errStr := stderr.String()

	if err != nil {
		return outStr, errStr, classifyError(err, outStr+errStr)
	}
	return outStr, errStr, nil
}

func classifyError(err error, stderr string) error {
	lower := strings.ToLower(stderr + " " + err.Error())
	if strings.Contains(lower, "authentication failed") ||
		strings.Contains(lower, "permission denied") ||
		strings.Contains(lower, "could not read from remote repository") {
		return fmt.Errorf("%w: %s", ErrAuthFailed, strings.TrimSpace(stderr))
	}
	if strings.Contains(lower, "non-fast-forward") ||
		strings.Contains(lower, "fetch first") ||
		strings.Contains(lower, "updates were rejected because") {
		return fmt.Errorf("%w: %s", ErrNonFastForward, strings.TrimSpace(stderr))
	}
	if strings.Contains(lower, "conflict") ||
		strings.Contains(lower, "automatic merge failed") {
		return fmt.Errorf("%w: %s", ErrConflict, strings.TrimSpace(stderr))
	}
	if strings.Contains(lower, "nothing to commit") {
		return ErrNothingToCommit
	}
	if detail := strings.TrimSpace(stderr); detail != "" {
		return fmt.Errorf("git: %s", detail)
	}
	return err
}
