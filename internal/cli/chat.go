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
		fmt.Println(application.Welcome(ctx))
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

// replState is the terminal state of one one-shot turn.
type replState struct {
	application  *app.App
	tty          bool
	allowAll     bool
	allowedTools map[string]bool
	md           *render.Markdown
	frame        int
	spinning     bool
}

// consume renders a turn. All terminal output happens on this goroutine;
// confirmations requested by the assistant are handed over via confirms.
func consume(ctx context.Context, application *app.App, events <-chan assistant.Event) error {
	tty := isTerminal()
	r := &replState{
		application:  application,
		tty:          tty,
		spinning:     tty,
		allowedTools: map[string]bool{},
		md:           render.NewMarkdown(min(termWidth(), 100)),
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			if r.spinning {
				r.frame++
				printSpinner(r.frame)
			}
		case req := <-application.Confirms:
			r.confirm(ctx, req)
		case event, ok := <-events:
			if !ok {
				r.flush()
				if ctx.Err() != nil {
					printSystem("  ⏹ stopped")
				}
				return nil
			}
			done, err := r.handleEvent(event)
			if done {
				return err
			}
		}
	}
}

// show clears the spinner before anything else is printed.
func (r *replState) show(text string) {
	if text == "" {
		return
	}
	if r.tty {
		fmt.Print(clearLine)
	}
	fmt.Print(text)
}

func (r *replState) flush() {
	r.show(r.md.Flush())
	if r.tty {
		fmt.Print(clearLine)
	}
}

func (r *replState) confirm(ctx context.Context, req app.ConfirmRequest) {
	r.flush()
	// Merges, comments, and reviews are asked even after "allow all".
	explicit := r.application.RequiresExplicitApproval(req.Tool, req.Args)
	if !explicit && (r.allowAll || r.allowedTools[req.Tool]) {
		req.Reply <- true
		return
	}
	allow, all, tool := confirmTool(ctx, r.application, req)
	if explicit {
		req.Reply <- allow
		return
	}
	r.allowAll = all
	if tool {
		r.allowedTools[req.Tool] = true
	}
	req.Reply <- allow
}

func (r *replState) handleEvent(event assistant.Event) (bool, error) {
	switch event.Type {
	case assistant.EventToken:
		if r.tty {
			r.show(r.md.Write(event.Text))
		} else {
			fmt.Print(event.Text)
		}
	case assistant.EventToolCall:
		if r.tty {
			r.flush()
			fmt.Println(render.ToolCall(event.Tool, event.Args, termWidth()))
		}
	case assistant.EventToolResult:
		if r.tty {
			r.flush()
			fmt.Println(render.ToolResult(event.Tool, event.Args, event.Text, event.Failed, termWidth()))
		}
	case assistant.EventDone:
		r.flush()
		if !r.tty {
			fmt.Println()
		} else if event.Usage != nil {
			printSystem(fmt.Sprintf("  %d in · %d out tokens", event.Usage.InputTokens, event.Usage.OutputTokens))
		}
		return true, nil
	case assistant.EventError:
		r.flush()
		if event.Err == nil {
			return true, errors.New("stream failed")
		}
		return true, fmt.Errorf("%s: %s", event.Err.Kind, event.Err.Message)
	}
	return false, nil
}
