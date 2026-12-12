// exec.go runs whitelisted gh commands with no prompts, a timeout, and typed
// errors that tell the developer how to fix the problem.
package gh

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

func (c *Client) run(ctx context.Context, args ...string) (string, error) {
	return c.runWithTimeout(ctx, c.timeout, args...)
}

// runInput is run with a request body on stdin.
func (c *Client) runInput(ctx context.Context, input string, args ...string) (string, error) {
	return c.exec(ctx, c.timeout, input, args...)
}

func (c *Client) runLong(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	if timeout <= 0 {
		timeout = c.timeout
	}
	return c.runWithTimeout(ctx, timeout, args...)
}

func (c *Client) runWithTimeout(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	return c.exec(ctx, timeout, "", args...)
}

func (c *Client) exec(ctx context.Context, timeout time.Duration, input string, args ...string) (string, error) {
	if err := validateArgs(args); err != nil {
		return "", err
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(ctx, "gh", args...) // #nosec G204 -- validated subcommand and argument slice, never a shell
	cmd.Dir = c.repoRoot
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1")

	var stdout, stderr bytes.Buffer
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	} else if devnull, err := os.Open(os.DevNull); err == nil {
		// gh must never wait for a prompt or an inherited terminal.
		defer func() { _ = devnull.Close() }()
		cmd.Stdin = devnull
	}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		return stdout.String(), classifyRunError(ctx, err, stderr.String(), args)
	}
	return stdout.String(), nil
}

func (c *Client) runJSON(ctx context.Context, dst any, args ...string) error {
	out, err := c.run(ctx, args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(out), dst); err != nil {
		return fmt.Errorf("decode gh JSON for %s: %w", strings.Join(args[:min(len(args), 2)], " "), err)
	}
	return nil
}

func notInstalledError() error {
	return fmt.Errorf("%w: install gh from https://cli.github.com", ErrNotInstalled)
}

func classifyRunError(ctx context.Context, err error, stderr string, args []string) error {
	if errors.Is(err, exec.ErrNotFound) {
		return notInstalledError()
	}
	var execErr *exec.Error
	if errors.As(err, &execErr) && errors.Is(execErr.Err, exec.ErrNotFound) {
		return notInstalledError()
	}
	if ctx.Err() != nil {
		return fmt.Errorf("gh %s: %w", strings.Join(args[:min(len(args), 2)], " "), ctx.Err())
	}
	return classifyError(err, stderr)
}

type errorMatcher struct {
	needles []string
	build   func(stderr string) error
}

var errorMatchers = []errorMatcher{
	{
		needles: []string{"not logged", "no oauth token", "authentication", "gh auth login", "http 401"},
		build: func(string) error {
			return fmt.Errorf("%w: run gh auth login", ErrNotAuthenticated)
		},
	},
	{
		needles: []string{"no git remotes", "no remotes", "no remote"},
		build: func(string) error {
			return fmt.Errorf("%w: add a GitHub remote with git remote add origin <url>", ErrNoRemote)
		},
	},
	{
		needles: []string{"known github host", "not a github"},
		build: func(string) error {
			return fmt.Errorf("%w: point origin at github.com", ErrNotGitHub)
		},
	},
	{
		needles: []string{"not found", "could not resolve", "no pull requests found", "no workflow runs found"},
		build: func(stderr string) error {
			return fmt.Errorf("%w: %s", ErrNotFound, strings.TrimSpace(stderr))
		},
	},
}

func classifyError(err error, stderr string) error {
	lower := strings.ToLower(stderr + " " + err.Error())
	for _, matcher := range errorMatchers {
		for _, needle := range matcher.needles {
			if strings.Contains(lower, needle) {
				return matcher.build(stderr)
			}
		}
	}
	if detail := strings.TrimSpace(stderr); detail != "" {
		return fmt.Errorf("gh: %s", detail)
	}
	return err
}
