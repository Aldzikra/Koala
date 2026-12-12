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
	if err := validateArgs(args); err != nil {
		return "", "", err
	}
	return c.execGit(ctx, input, args...)
}

func validateArgs(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: empty subcommand", ErrInvalidSubcommand)
	}
	subcmd := args[0]
	if !whitelistedSubcommands[subcmd] {
		return fmt.Errorf("%w: %s", ErrInvalidSubcommand, subcmd)
	}

	// Reject force flags
	for _, arg := range args {
		if arg == "--force" || arg == "-f" || strings.HasPrefix(arg, "--force=") || strings.HasPrefix(arg, "--force-with-lease") {
			return fmt.Errorf("%w: force flag not allowed", ErrForbidden)
		}
	}
	if check, ok := argumentRules[subcmd]; ok {
		return check(args[1:])
	}
	return nil
}

// argumentRules narrow the subcommands that could otherwise destroy work.
var argumentRules = map[string]func([]string) error{
	"rm":          validateRm,
	"revert":      validateRevert,
	"push":        validatePush,
	"merge":       validateSequence,
	"rebase":      validateSequence,
	"cherry-pick": validateSequence,
	"reset":       validateReset,
}

// resetFlags are the only reset modes the wrapper accepts. Short forms such as
// -q or --quiet are rejected with them.
var resetFlags = map[string]bool{
	"--soft": true, "--mixed": true, "--hard": true, "--keep": true,
}

// validateReset only lets Reset build the command: one mode plus a ref, or
// paths after "--". A bare pathspec could be read as a ref and is refused.
func validateReset(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: reset needs a mode or -- <paths>", ErrForbidden)
	}
	if args[0] == "--" {
		_, err := checkPaths(args[1:])
		return err
	}
	if !resetFlags[args[0]] {
		return fmt.Errorf("%w: reset %s not allowed", ErrForbidden, args[0])
	}
	if len(args) != 2 {
		return fmt.Errorf("%w: reset takes one target ref", ErrForbidden)
	}
	return checkRef(args[1])
}

// validateSequence only lets an unfinished operation be continued or aborted.
func validateSequence(args []string) error {
	if len(args) != 1 || (args[0] != "--continue" && args[0] != "--abort") {
		return fmt.Errorf("%w: only --continue or --abort is allowed", ErrForbidden)
	}
	return nil
}

// validateRm only allows untracking; the file on disk must survive.
func validateRm(args []string) error {
	if len(args) < 3 || args[0] != "--cached" || args[1] != "--" {
		return fmt.Errorf("%w: rm is only allowed as rm --cached -- <paths>", ErrForbidden)
	}
	return nil
}

func validateRevert(args []string) error {
	abort := len(args) == 1 && (args[0] == "--abort" || args[0] == "--continue")
	commit := len(args) == 2 && args[0] == "--no-edit"
	if !abort && !commit {
		return fmt.Errorf("%w: only revert --no-edit <commit> is allowed", ErrForbidden)
	}
	return nil
}

// validatePush refuses every way of deleting or rewriting remote refs.
// DeleteRemoteBranch is the one exception and does not go through here.
func validatePush(args []string) error {
	for _, arg := range args {
		if arg == "--delete" || arg == "-d" || arg == "--mirror" || arg == "--prune" ||
			strings.HasPrefix(arg, ":") || strings.HasPrefix(arg, "+") {
			return fmt.Errorf("%w: push %s not allowed", ErrForbidden, arg)
		}
	}
	return nil
}

func (c *Client) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // git subcommand execution with whitelisted subcommands and args slice
	cmd.Dir = c.repoRoot
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "LC_ALL=C")
	return cmd
}

func (c *Client) execGit(ctx context.Context, input string, args ...string) (string, string, error) {
	cmd := c.command(ctx, args...)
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
