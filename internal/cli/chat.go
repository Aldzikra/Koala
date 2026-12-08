package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/cli/app"
	"github.com/aldzikra/koala/internal/cli/render"
)

func runOnce(ctx context.Context, application *app.App, message string) error {
	if isTerminal() {
		fmt.Println(renderWelcome(ctx, application))
		fmt.Println()
	}
	return runTurn(ctx, application, message)
}

// runTurn sends one message; ctrl+c stops the turn rather than the program.
func runTurn(ctx context.Context, application *app.App, message string) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	if isTerminal() {
		printSpinner(0)
		defer fmt.Print(clearLine)
	}
	events, err := application.Assistant.Stream(ctx, assistant.ChatInput{
		RepoRoot: application.Cfg.RepoRoot,
		Message:  message,
		Files:    application.Files,
	})
	if err != nil {
		return err
	}
	return consume(ctx, application, events)
}

// runREPL chats over plain pipes; terminals get the TUI instead.
func runREPL(ctx context.Context, application *app.App) error {
	for {
		input, err := readLine(ctx)
		if err != nil {
			return nil
		}
		switch line := strings.TrimSpace(input); line {
		case "":
		case "/exit", "/quit":
			return nil
		case "/clear":
			if _, err := application.Sessions.Clear(ctx, application.Cfg.RepoRoot); err != nil {
				printError(err.Error())
			}
		default:
			if err := runTurn(ctx, application, line); err != nil {
				printError(err.Error())
			}
		}
	}
}

// consume renders a turn. All terminal output happens on this goroutine;
// confirmations requested by the assistant are handed over via confirms.
func consume(ctx context.Context, application *app.App, events <-chan assistant.Event) error {
	tty, allowAll := isTerminal(), false
	allowedTools := map[string]bool{}
	md := render.NewMarkdown(min(termWidth(), 100))

	frame, spinning := 0, tty
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	// show clears the spinner before anything else is printed.
	show := func(text string) {
		if text == "" {
			return
		}
		if tty {
			fmt.Print(clearLine)
		}
		fmt.Print(text)
	}
	flush := func() {
		show(md.Flush())
		if tty {
			fmt.Print(clearLine)
		}
	}

	for {
		select {
		case <-ticker.C:
			if spinning {
				frame++
				printSpinner(frame)
			}
		case req := <-application.Confirms:
			flush()
			if allowAll || allowedTools[req.Tool] {
				req.Reply <- true
				continue
			}
			var allow, tool bool
			allow, allowAll, tool = confirmTool(ctx, application, req)
			if tool {
				allowedTools[req.Tool] = true
			}
			req.Reply <- allow
		case event, ok := <-events:
			if !ok {
				flush()
				if ctx.Err() != nil {
					printSystem("  ⏹ stopped")
				}
				return nil
			}
			switch event.Type {
			case assistant.EventToken:
				if tty {
					show(md.Write(event.Text))
				} else {
					fmt.Print(event.Text)
				}
			case assistant.EventToolCall:
				if tty {
					flush()
					fmt.Println(render.ToolCall(event.Tool, event.Args, termWidth()))
				}
			case assistant.EventToolResult:
				if tty {
					flush()
					fmt.Println(render.ToolResult(event.Tool, event.Args, event.Text, event.Failed, termWidth()))
				}
			case assistant.EventDone:
				flush()
				if !tty {
					fmt.Println()
				} else if event.Usage != nil {
					printSystem(fmt.Sprintf("  %d in · %d out tokens", event.Usage.InputTokens, event.Usage.OutputTokens))
				}
				return nil
			case assistant.EventError:
				flush()
				if event.Err == nil {
					return errors.New("stream failed")
				}
				return fmt.Errorf("%s: %s", event.Err.Kind, event.Err.Message)
			}
		}
	}
}
