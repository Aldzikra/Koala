package main

import (
	"fmt"
	"os"

	"github.com/charmbracelet/lipgloss"

	"github.com/aldzikra/koala/pkg/logger"
)

var (
	brass  = lipgloss.Color("#F2A33A")
	teal   = lipgloss.Color("#5EC4B6")
	green  = lipgloss.Color("#7FD17F")
	red    = lipgloss.Color("#F2766B")
	muted  = lipgloss.Color("#8A8A8A")
	bold   = lipgloss.NewStyle().Bold(true)
	brassB = bold.Foreground(brass)
	tealS  = lipgloss.NewStyle().Foreground(teal)
	greenS = lipgloss.NewStyle().Foreground(green)
	redS   = lipgloss.NewStyle().Foreground(red)
	mutedS = lipgloss.NewStyle().Foreground(muted)
)

func printHeader(version string) {
	fmt.Printf("%s  %s\n", brassB.Render("ʕ•ᴥ•ʔ koala"), mutedS.Render("v"+version))
}

func printPrompt() {
	fmt.Print(brassB.Render("❯ "))
}

func printAssistantMarker() {
	fmt.Print(tealS.Render("ʕ•ᴥ•ʔ "))
}

func printToken(text string) {
	fmt.Print(text)
}

func endResponse() {
	fmt.Println()
}

func printSystem(message string) {
	fmt.Println(mutedS.Render(message))
}

func printSuccess(message string) {
	fmt.Println(greenS.Render(message))
}

func printError(message string) {
	fmt.Fprintln(os.Stderr, redS.Render("error: ")+logger.RedactString(message))
}

func printHelp() {
	fmt.Println(tealS.Render("commands"))
	fmt.Println("  /help         show this help")
	fmt.Println("  /clear        archive this conversation and start fresh")
	fmt.Println("  /exit, /quit  leave the chat")
}

func isTerminal() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
