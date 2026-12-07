package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	"github.com/aldzikra/koala/pkg/logger"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"
)

// setProtectedBranches mirrors the git policy into the preview so a push to a
// protected branch is visibly called out before approval.
func setProtectedBranches(branches []string) { render.SetProtectedBranches(branches) }

func mentionsKey(message string) bool { return render.MentionsKey(message) }

// confirmTool asks for approval in one-shot mode. all means stop asking for
// the rest of this run, and tool means stop asking for this tool only.
func confirmTool(ctx context.Context, application *app, req confirmRequest) (allow, all, tool bool) {
	if !isInteractive() {
		return false, false, false
	}
	fmt.Println(renderPreview(ctx, application, req.tool, req.args, termWidth()))
	fmt.Print("  Allow? " + theme.Styles.Fur.Render("[y]es / [t]ool / [a]ll / [N]o "))
	answer, err := readLine(ctx)
	if err != nil {
		fmt.Println()
		return false, false, false
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true, false, false
	case "t", "tool":
		return true, false, true
	case "a", "all":
		return true, true, false
	}
	return false, false, false
}

// clearTerminal starts on an empty screen. The old content is scrolled up
// rather than erased, so it stays in the scrollback.
func clearTerminal() {
	if _, height, err := term.GetSize(os.Stdout.Fd()); err == nil {
		fmt.Print(strings.Repeat("\n", max(height-1, 0)) + "\x1b[H\x1b[2J")
	}
}

func printBox(title string, lines []string) {
	body := append([]string{theme.Styles.EarBold.Render(title)}, lines...)
	fmt.Println(lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).BorderForeground(theme.Ear).
		Padding(0, 1).MarginLeft(2).
		Width(min(termWidth()-6, 96)).Render(strings.Join(body, "\n")))
}

// confirm asks a yes/no question. Anything but an explicit yes, including a
// non-interactive terminal, means no.
func confirm(ctx context.Context, question string) bool {
	if !isInteractive() {
		return false
	}
	fmt.Print(question + " " + theme.Styles.Fur.Render("[y/N] "))
	answer, err := readLine(ctx)
	if err != nil {
		fmt.Println()
		return false
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

var (
	stdinOnce  sync.Once
	stdinLines = make(chan string)
)

// readLine is the only stdin reader, shared by the chat prompt and
// confirmations so neither buffers the other's input. It returns io.EOF at end
// of input and stops waiting when ctx is canceled.
func readLine(ctx context.Context) (string, error) {
	stdinOnce.Do(func() {
		go func() {
			defer close(stdinLines)
			reader := bufio.NewReader(os.Stdin)
			for {
				line, err := reader.ReadString('\n')
				if line != "" {
					stdinLines <- strings.TrimRight(line, "\r\n")
				}
				if err != nil {
					return
				}
			}
		}()
	})
	select {
	case line, ok := <-stdinLines:
		if !ok {
			return "", io.EOF
		}
		return line, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

const clearLine = "\r\x1b[K"

func printSpinner(frame int) {
	fmt.Print(clearLine + "  " + theme.Styles.EarBold.Render(spinnerFrames[frame%len(spinnerFrames)]) +
		theme.Styles.Fur.Render(" thinking… ctrl+c to stop"))
}

func printSystem(message string) {
	fmt.Println(theme.Styles.Fur.Render(message))
}

func printSuccess(message string) {
	fmt.Println(theme.Styles.Sprout.Render("✓ " + message))
}

func printError(message string) {
	fmt.Fprintln(os.Stderr, theme.Styles.Ember.Render("✗ ")+logger.RedactString(message))
	if mentionsKey(message) {
		fmt.Fprintln(os.Stderr, theme.Styles.Fur.Render("  to set or replace the key: koala auth"))
	}
}

func isTerminal() bool { return term.IsTerminal(os.Stdout.Fd()) }

func isInteractive() bool { return isTerminal() && term.IsTerminal(os.Stdin.Fd()) }

func termWidth() int {
	if width, _, err := term.GetSize(os.Stdout.Fd()); err == nil && width > 20 {
		return width
	}
	return 80
}
