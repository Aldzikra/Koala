package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/version"
)

func runOnce(ctx context.Context, application *app, message string) error {
	if isTerminal() {
		printHeader(version.Version)
	}
	events, err := application.assistant.Stream(ctx, assistant.ChatInput{
		RepoRoot: application.cfg.RepoRoot,
		Message:  message,
		Files:    application.files,
	})
	if err != nil {
		return err
	}
	return consume(events)
}

func runREPL(ctx context.Context, application *app) error {
	printHeader(version.Version)
	printResume(ctx, application)
	printSystem("type /help for commands, /exit to quit")
	fmt.Println()

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	for {
		if ctx.Err() != nil {
			return nil
		}
		printPrompt()
		if !scanner.Scan() {
			fmt.Println()
			if err := scanner.Err(); err != nil {
				return fmt.Errorf("read input: %w", err)
			}
			return nil
		}

		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		switch line {
		case "/exit", "/quit":
			printSuccess("bye ʕ•ᴥ•ʔ")
			return nil
		case "/help":
			printHelp()
			continue
		case "/clear":
			if _, err := application.sessions.Clear(ctx, application.cfg.RepoRoot); err != nil {
				printError(err.Error())
				continue
			}
			printSuccess("session cleared — starting fresh ʕ•ᴥ•ʔ")
			continue
		}
		if strings.HasPrefix(line, "/") {
			printError(fmt.Sprintf("unknown command %q", line))
			continue
		}

		events, err := application.assistant.Stream(ctx, assistant.ChatInput{
			RepoRoot: application.cfg.RepoRoot,
			Message:  line,
			Files:    application.files,
		})
		if err != nil {
			printError(err.Error())
			continue
		}

		fmt.Println()
		printAssistantMarker()
		if err := consume(events); err != nil {
			printError(err.Error())
		}
		fmt.Println()
	}
}

// printResume tells the developer whether an earlier conversation is being
// continued. Koala keeps one active session per repository, so this is always
// the same conversation until /clear is used.
func printResume(ctx context.Context, application *app) {
	current, ok, err := application.sessions.Lookup(ctx, application.cfg.RepoRoot)
	if err != nil {
		printError(err.Error())
		return
	}

	switch {
	case ok:
		history, historyErr := application.sessions.History(ctx, current.ID)
		if historyErr != nil {
			printError(historyErr.Error())
			return
		}
		if len(history) > 0 {
			printSystem(fmt.Sprintf("resumed session — %d earlier message(s)", len(history)))
		} else {
			printSystem("resumed empty session")
		}
	case opts.continueSession:
		printSystem("no previous session found — starting a new one")
	}

	if len(application.files) > 0 {
		printSystem("context files: " + strings.Join(application.files, ", "))
	}
}

func consume(events <-chan assistant.Event) error {
	for event := range events {
		switch event.Type {
		case assistant.EventToken:
			printToken(event.Text)
		case assistant.EventDone:
			endResponse()
			return nil
		case assistant.EventError:
			fmt.Println()
			if event.Err == nil {
				return errors.New("stream failed")
			}
			return fmt.Errorf("%s: %s", event.Err.Kind, event.Err.Message)
		}
	}
	return nil
}
