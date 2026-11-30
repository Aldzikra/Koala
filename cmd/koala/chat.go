package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/aldzikra/koala/internal/assistant"
	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/internal/version"
)

func runOnce(ctx context.Context, cfg *config.Config, message string) error {
	svc, err := buildService(ctx, cfg)
	if err != nil {
		return err
	}
	if isTerminal() {
		printHeader(version.Version)
	}
	events, err := svc.Stream(ctx, assistant.ChatInput{RepoRoot: cfg.RepoRoot, Message: message})
	if err != nil {
		return err
	}
	return consume(events)
}

func runREPL(ctx context.Context, cfg *config.Config) error {
	svc, err := buildService(ctx, cfg)
	if err != nil {
		return err
	}

	printHeader(version.Version)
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
		}
		if strings.HasPrefix(line, "/") {
			printError(fmt.Sprintf("unknown command %q", line))
			continue
		}

		events, err := svc.Stream(ctx, assistant.ChatInput{RepoRoot: cfg.RepoRoot, Message: line})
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
