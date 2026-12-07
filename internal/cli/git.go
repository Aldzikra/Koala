package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/internal/provider"
	"github.com/aldzikra/koala/pkg/git"
	"github.com/aldzikra/koala/pkg/llm"
)

const maxCommitDiffBytes = 100 << 10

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
	client := git.New(resolveRepoRoot(cfg))

	diff, err := client.Diff(ctx, true)
	if err != nil {
		return fmt.Errorf("get staged diff: %w", err)
	}
	if o.all {
		unstaged, diffErr := client.Diff(ctx, false)
		if diffErr != nil {
			return fmt.Errorf("get diff: %w", diffErr)
		}
		diff += unstaged
	}
	if strings.TrimSpace(diff) == "" {
		return errors.New("no staged changes found; run 'git add' first")
	}

	message := o.message
	if message == "" {
		printSystem("  generating commit message…")
		if message, err = generateCommitMessage(ctx, cfg, diff); err != nil {
			return fmt.Errorf("generate commit message (use -m to write your own): %w", err)
		}
	}

	for !o.yes {
		printBox("commit message", strings.Split(render.Sanitize(message), "\n"))
		fmt.Print("  Commit? " + theme.Styles.Fur.Render("[y]es / [e]dit / [N]o "))
		answer, readErr := readLine(ctx)
		if readErr != nil {
			fmt.Println()
		}
		answer = strings.ToLower(strings.TrimSpace(answer))
		if answer == "y" || answer == "yes" {
			break
		}
		if answer != "e" && answer != "edit" {
			printSystem("  cancelled")
			return nil
		}
		// ponytail: one-line edit; open $EDITOR if multi-line edits are needed.
		fmt.Print(theme.Styles.EarBold.Render("  message › "))
		if edited, editErr := readLine(ctx); editErr == nil && strings.TrimSpace(edited) != "" {
			message = strings.TrimSpace(edited)
		}
	}

	if err := client.Commit(ctx, git.CommitOptions{Message: message, All: o.all}); err != nil {
		return err
	}
	subject, _, _ := strings.Cut(message, "\n")
	printSuccess("committed: " + render.Sanitize(subject))
	return nil
}

func generateCommitMessage(ctx context.Context, cfg *config.Config, diff string) (string, error) {
	if err := cfg.ValidateForChat(); err != nil {
		return "", err
	}
	client, err := provider.New(ctx, cfg)
	if err != nil {
		return "", err
	}
	if len(diff) > maxCommitDiffBytes {
		diff = strings.ToValidUTF8(diff[:maxCommitDiffBytes], "") + "\n(diff truncated)"
	}
	resp, err := client.Chat(ctx, llm.ChatRequest{
		SystemInstruction: "Write a concise conventional commit message (feat:, fix:, chore:, ...) for the git diff. Output only the message, without markdown.",
		Messages:          []llm.Message{{Role: llm.RoleUser, Content: diff}},
	})
	if err != nil {
		return "", err
	}
	message := strings.TrimSpace(strings.Trim(strings.TrimSpace(resp.Content), "`"))
	if message == "" {
		return "", errors.New("the model returned an empty message")
	}
	return message, nil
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
	client := git.New(resolveRepoRoot(cfg))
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
	client := git.New(resolveRepoRoot(cfg))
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

// gitTurn runs /commit, /push or /pull as a turn, so it shares the permission
// dialog and rendering with the tools the model calls.
func (a *app) gitTurn(ctx context.Context, name, message string) (<-chan assistant.Event, error) {
	args := map[string]any{}
	if name == "/commit" {
		diff, err := git.New(a.repoRoot).Diff(ctx, true)
		if err != nil {
			return nil, fmt.Errorf("get staged diff: %w", err)
		}
		if strings.TrimSpace(diff) == "" {
			return nil, errors.New("nothing is staged; ask Koala to commit your changes, or run git add first")
		}
		if message == "" {
			if message, err = generateCommitMessage(ctx, a.Cfg, diff); err != nil {
				return nil, fmt.Errorf("generate commit message: %w", err)
			}
		}
		args["message"] = message
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}

	toolName := "git_" + strings.TrimPrefix(name, "/")
	events := make(chan assistant.Event)
	go func() {
		defer close(events)
		emit := func(event assistant.Event) {
			select {
			case events <- event:
			case <-ctx.Done():
			}
		}
		emit(assistant.Event{Type: assistant.EventToolCall, Tool: toolName, Args: raw})
		if !askUser(ctx, a.Confirms, confirmRequest{tool: toolName, args: raw, slash: name}) {
			emit(assistant.Event{Type: assistant.EventToolResult, Tool: toolName, Text: "not approved", Failed: true})
			return
		}
		result, err := a.tools.Execute(ctx, toolName, raw)
		text := result.Content
		if err != nil {
			result.Error = err.Error()
		}
		if result.Error != "" {
			text = result.Error
		}
		emit(assistant.Event{Type: assistant.EventToolResult, Tool: toolName, Text: text, Failed: result.Error != ""})
	}()
	return events, nil
}

func commitMessage(args json.RawMessage) string {
	var in struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(args, &in)
	return in.Message
}
