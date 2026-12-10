package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/internal/tool"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/gitsec"
)

var errCriticalFindings = errors.New("critical security findings")

// hookMarker identifies a pre-commit hook that Koala may replace or remove.
const hookMarker = "# koala-security-hook"

const hookScript = "#!/bin/sh\n" + hookMarker + "\nexec koala security --staged\n"

type securityOptions struct {
	history bool
	json    bool
	staged  bool
}

func newSecurityCmd() *cobra.Command {
	var o securityOptions
	cmd := &cobra.Command{
		Use:   "security",
		Short: "Check the repository for leaked or leakable secrets",
		Long:  "Reports secret files, secrets in staged changes, and risky git settings. Exits with status 1 when a finding is critical.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			return runSecurity(cmd.Context(), cmd.OutOrStdout(), app.ResolveRepoRoot(cfg), cfg.Security.AllowPaths, o)
		},
	}
	cmd.Flags().BoolVar(&o.history, "history", false, "also scan the newest 500 commits")
	cmd.Flags().BoolVar(&o.json, "json", false, "print findings as JSON")
	cmd.Flags().BoolVar(&o.staged, "staged", false, "check only what is staged, for a pre-commit hook")
	cmd.AddCommand(newSecurityHookCmd())
	return cmd
}

func runSecurity(ctx context.Context, out io.Writer, root string, allow []string, o securityOptions) error {
	opts := gitsec.Options{History: o.history, AllowPaths: allow}
	if o.staged {
		opts.Scope = gitsec.ScopeStaged
	}
	findings, err := tool.SecurityAudit(ctx, root, repository.NewService(repository.Options{}), opts)
	if err != nil {
		return err
	}
	if o.json {
		if findings == nil {
			findings = []gitsec.Finding{}
		}
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(findings); err != nil {
			return err
		}
	} else {
		lines := render.FormatToolOutput("security_check", nil, tool.FormatFindings(findings))
		_, _ = fmt.Fprintln(out, strings.TrimRight(strings.Join(lines, "\n"), "\n"))
	}
	if gitsec.HasCritical(findings) {
		return errCriticalFindings
	}
	return nil
}

func newSecurityHookCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "hook", Short: "Manage the pre-commit security hook", Args: cobra.NoArgs}
	var force bool
	install := &cobra.Command{
		Use:   "install",
		Short: "Install a pre-commit hook that runs koala security --staged",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := hookPath(cmd)
			if err != nil {
				return err
			}
			return installHook(cmd.OutOrStdout(), path, force)
		},
	}
	install.Flags().BoolVar(&force, "force", false, "replace a hook that Koala did not write")
	uninstall := &cobra.Command{
		Use:   "uninstall",
		Short: "Remove the pre-commit hook Koala installed",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := hookPath(cmd)
			if err != nil {
				return err
			}
			return uninstallHook(cmd.OutOrStdout(), path)
		},
	}
	cmd.AddCommand(install, uninstall)
	return cmd
}

func hookPath(cmd *cobra.Command) (string, error) {
	cfg, err := loadConfig(cmd)
	if err != nil {
		return "", err
	}
	root := app.ResolveRepoRoot(cfg)
	path, err := git.New(root).GitPath(cmd.Context(), "hooks/pre-commit")
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	return path, nil
}

// readHook returns the current hook, and whether one exists.
func readHook(path string) (string, bool, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the repository's own hook path, as git reports it
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	return string(data), err == nil, err
}

func installHook(out io.Writer, path string, force bool) error {
	body, exists, err := readHook(path)
	if err != nil {
		return err
	}
	if exists && !strings.Contains(body, hookMarker) && !force {
		return fmt.Errorf("%s already exists and was not written by Koala; use --force to replace it", path)
	}
	_, _ = fmt.Fprintf(out, "writing %s:\n\n%s\n", path, hookScript)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(hookScript), 0o700); err != nil { //nolint:gosec // a git hook must be executable
		return err
	}
	return os.Chmod(path, 0o700) //nolint:gosec // WriteFile keeps the mode of a replaced file
}

func uninstallHook(out io.Writer, path string) error {
	body, exists, err := readHook(path)
	if err != nil {
		return err
	}
	if !exists {
		_, _ = fmt.Fprintln(out, "no pre-commit hook installed")
		return nil
	}
	if !strings.Contains(body, hookMarker) {
		return fmt.Errorf("%s was not written by Koala; leaving it alone", path)
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(out, "removed "+path)
	return nil
}

// guardCommit applies the commit guard to "koala commit".
func guardCommit(ctx context.Context, client *git.Client, allow []string, all bool) error {
	findings, err := gitsec.Audit(ctx, client, gitsec.Options{Scope: gitsec.ScopeGuard, Worktree: all, AllowPaths: allow})
	if err != nil {
		return err
	}
	if !gitsec.HasCritical(findings) {
		return nil
	}
	return fmt.Errorf("%w; nothing was committed (security.allow_paths lets a file through)\n%s",
		errCriticalFindings, tool.FormatFindings(gitsec.Actionable(findings)))
}
