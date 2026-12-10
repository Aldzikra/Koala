package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/pkg/git"
)

var errNeedsYes = errors.New("not an interactive terminal; pass --yes to confirm")

type commitOptions struct {
	message string
	all     bool
	yes     bool
}

func newCommitCmd() *cobra.Command {
	var o commitOptions
	cmd := &cobra.Command{
		Use:   "commit",
		Short: "Generate commit message from staged changes, confirm, and commit",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			return commit(cmd.Context(), cfg, o)
		},
	}
	cmd.Flags().StringVarP(&o.message, "message", "m", "", "commit message")
	cmd.Flags().BoolVarP(&o.all, "all", "a", false, "stage all tracked modified and deleted files")
	cmd.Flags().BoolVarP(&o.yes, "yes", "y", false, "skip confirmation")
	return cmd
}

func commit(ctx context.Context, cfg *config.Config, o commitOptions) error {
	if !o.yes && !isInteractive() {
		return errNeedsYes
	}
	client := git.New(app.ResolveRepoRoot(cfg))

	diff, err := stagedDiff(ctx, client, o.all)
	if err != nil {
		return err
	}
	if strings.TrimSpace(diff) == "" {
		return errors.New("no staged changes found; run 'git add' first")
	}

	if err := guardCommit(ctx, client, cfg.Security.AllowPaths, o.all); err != nil {
		return err
	}

	message, err := commitMessage(ctx, cfg, diff, o.message)
	if err != nil {
		return err
	}
	if !o.yes {
		message, err = confirmCommit(ctx, message)
		if err != nil {
			return err
		}
		if message == "" {
			return nil
		}
	}

	if err := client.Commit(ctx, git.CommitOptions{Message: message, All: o.all}); err != nil {
		return err
	}
	subject, _, _ := strings.Cut(message, "\n")
	printSuccess("committed: " + render.Sanitize(subject))
	return nil
}

func stagedDiff(ctx context.Context, client *git.Client, all bool) (string, error) {
	diff, err := client.Diff(ctx, true)
	if err != nil {
		return "", fmt.Errorf("get staged diff: %w", err)
	}
	if all {
		unstaged, diffErr := client.Diff(ctx, false)
		if diffErr != nil {
			return "", fmt.Errorf("get diff: %w", diffErr)
		}
		diff += unstaged
	}
	return diff, nil
}

func commitMessage(ctx context.Context, cfg *config.Config, diff, message string) (string, error) {
	if message != "" {
		return message, nil
	}
	printSystem("  generating commit message…")
	message, err := generateCommitMessage(ctx, cfg, diff)
	if err != nil {
		return "", fmt.Errorf("generate commit message (use -m to write your own): %w", err)
	}
	return message, nil
}

// confirmCommit shows the message and lets the user accept, edit or cancel it.
// It returns an empty message when the user cancels.
func confirmCommit(ctx context.Context, message string) (string, error) {
	for {
		printBox("commit message", strings.Split(render.Sanitize(message), "\n"))
		fmt.Print("  Commit? " + theme.Styles.Fur.Render("[y]es / [e]dit / [N]o "))
		answer, readErr := readLine(ctx)
		if readErr != nil {
			fmt.Println()
		}
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "y", "yes":
			return message, nil
		case "e", "edit":
			message = editCommitMessage(ctx, message)
		default:
			printSystem("  cancelled")
			return "", nil
		}
	}
}

func editCommitMessage(ctx context.Context, message string) string {
	// ponytail: one-line edit; open $EDITOR if multi-line edits are needed.
	fmt.Print(theme.Styles.EarBold.Render("  message › "))
	edited, err := readLine(ctx)
	if err != nil || strings.TrimSpace(edited) == "" {
		return message
	}
	return strings.TrimSpace(edited)
}

func generateCommitMessage(ctx context.Context, cfg *config.Config, diff string) (string, error) {
	return app.GenerateCommitMessage(ctx, cfg, diff)
}

func newPushCmd() *cobra.Command {
	var o git.PushOptions
	var yes bool
	cmd := &cobra.Command{
		Use:   "push",
		Short: "Push commits to remote repository with confirmation",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			return push(cmd.Context(), cfg, o, yes)
		},
	}
	cmd.Flags().StringVar(&o.Remote, "remote", "", "remote name (default origin)")
	cmd.Flags().StringVar(&o.Branch, "branch", "", "branch name (default current branch)")
	cmd.Flags().BoolVarP(&o.SetUpstream, "set-upstream", "u", false, "set upstream")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "skip confirmation")
	return cmd
}

func push(ctx context.Context, cfg *config.Config, o git.PushOptions, yes bool) error {
	client := git.New(app.ResolveRepoRoot(cfg))
	target, err := describeTarget(ctx, client, o.Remote, o.Branch)
	if err != nil {
		return err
	}
	if ok, err := confirmRemote(ctx, "Push to "+target+"?", yes); !ok {
		return err
	}
	if err := client.Push(ctx, o); err != nil {
		return err
	}
	printSuccess("pushed to " + target)
	return nil
}

func newPullCmd() *cobra.Command {
	var o git.PullOptions
	var yes bool
	cmd := &cobra.Command{
		Use:   "pull",
		Short: "Pull changes from remote repository with confirmation",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			return pull(cmd.Context(), cfg, o, yes)
		},
	}
	cmd.Flags().StringVar(&o.Remote, "remote", "", "remote name (default: upstream)")
	cmd.Flags().StringVar(&o.Branch, "branch", "", "branch name (default: upstream)")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "skip confirmation")
	return cmd
}

func pull(ctx context.Context, cfg *config.Config, o git.PullOptions, yes bool) error {
	client := git.New(app.ResolveRepoRoot(cfg))
	question := "Pull from upstream?"
	if o.Remote != "" || o.Branch != "" {
		target, err := describeTarget(ctx, client, o.Remote, o.Branch)
		if err != nil {
			return err
		}
		question = "Pull from " + target + "?"
	}
	if ok, err := confirmRemote(ctx, question, yes); !ok {
		return err
	}
	if err := client.Pull(ctx, o); err != nil {
		return err
	}
	printSuccess("pulled")
	return nil
}

func describeTarget(ctx context.Context, client *git.Client, remote, branch string) (string, error) {
	if remote == "" {
		remote = "origin"
	}
	if branch == "" {
		current, err := client.CurrentBranch(ctx)
		if err != nil {
			return "", err
		}
		branch = current
	}
	return remote + "/" + branch, nil
}

func confirmRemote(ctx context.Context, question string, yes bool) (bool, error) {
	if yes {
		return true, nil
	}
	if !isInteractive() {
		return false, errNeedsYes
	}
	if !confirm(ctx, "  "+question) {
		printSystem("  cancelled")
		return false, nil
	}
	return true, nil
}
