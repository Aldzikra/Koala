package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"

	"github.com/aldzikra/koala/pkg/logger"
)

var (
	line   = lipgloss.Color("#2A2F36")
	nose   = lipgloss.Color("#2B2F36")
	ear    = lipgloss.Color("#E8A0A8")
	fur    = lipgloss.Color("#9AA5B1")
	bark   = lipgloss.Color("#C9A27E")
	text   = lipgloss.Color("#E6E8EB")
	sprout = lipgloss.Color("#8FCB7A")
	honey  = lipgloss.Color("#E3B75A")
	ember  = lipgloss.Color("#E7766B")
	rim    = lipgloss.Color("#4A515B") // box borders: visible on dark and light themes
	shade  = lipgloss.Color("#7C8794") // tool output, dimmer than answers

	// Activity colours, one per kind of tool, used for the label and tree.
	sky       = lipgloss.Color("#7FB3E0") // read: files, search, scans
	gitOrange = lipgloss.Color("#FF8A3D") // git: bright Git orange
	// write uses honey

	// Vivid diff and status colours, so changes stand out from prose.
	diffAdd   = lipgloss.Color("#56D364")
	diffDel   = lipgloss.Color("#FF7B72")
	diffMod   = lipgloss.Color("#F2CC60")
	diffHunk  = lipgloss.Color("#79C0FF")
	diffAddBg = lipgloss.Color("#12261E")

	// Bright tool palette.
	toolMeta  = lipgloss.Color("#C8D1DB")
	toolDim   = lipgloss.Color("#B0BAC5")
	toolBark  = lipgloss.Color("#FFB86B")
	toolSky   = lipgloss.Color("#4FC3FF")
	toolLav   = lipgloss.Color("#C792EA")
	toolWrite = lipgloss.Color("#FFD54A")
	diffDelBg = lipgloss.Color("#2D1518")

	// Span backgrounds. They never fill a panel.
	grepHitBg = lipgloss.Color("#3A3320")
	codeBg    = lipgloss.Color("#24272D")

	bold    = lipgloss.NewStyle().Bold(true)
	italic  = lipgloss.NewStyle().Italic(true)
	earS    = lipgloss.NewStyle().Foreground(ear)
	earB    = bold.Foreground(ear)
	lineS   = lipgloss.NewStyle().Foreground(line)
	noseBar = lipgloss.NewStyle().Background(nose).Foreground(text)
	barkS   = lipgloss.NewStyle().Foreground(bark)
	furS    = lipgloss.NewStyle().Foreground(fur)
	textS   = lipgloss.NewStyle().Foreground(text)
	shadeS  = lipgloss.NewStyle().Foreground(shade)
	shadeI  = shadeS.Italic(true)
	rimS    = lipgloss.NewStyle().Foreground(rim)
	skyLink = lipgloss.NewStyle().Foreground(sky).Underline(true)

	// Tool styles: everything a tool prints uses brighter colours than the
	// conversation, so activity stands out from Koala's prose.
	tMetaS    = lipgloss.NewStyle().Foreground(toolMeta)
	tDimS     = lipgloss.NewStyle().Foreground(toolDim)
	tDimI     = tDimS.Italic(true)
	tBarkS    = lipgloss.NewStyle().Foreground(toolBark)
	tSkyS     = lipgloss.NewStyle().Foreground(toolSky)
	tSkyB     = bold.Foreground(toolSky)
	tLavS     = lipgloss.NewStyle().Foreground(toolLav)
	tLavB     = bold.Foreground(toolLav)
	tOkS      = lipgloss.NewStyle().Foreground(diffAdd)
	tOkB      = bold.Foreground(diffAdd)
	tWarnS    = lipgloss.NewStyle().Foreground(diffMod)
	tWarnB    = bold.Foreground(diffMod)
	tErrS     = lipgloss.NewStyle().Foreground(diffDel)
	tErrB     = bold.Foreground(diffDel)
	gitB      = bold.Foreground(gitOrange)
	addS      = bold.Foreground(diffAdd)
	delS      = bold.Foreground(diffDel)
	modS      = bold.Foreground(diffMod)
	hunkS     = bold.Foreground(diffHunk)
	addLineS  = lipgloss.NewStyle().Foreground(diffAdd).Background(diffAddBg)
	delLineS  = lipgloss.NewStyle().Foreground(diffDel).Background(diffDelBg)
	sproutS   = lipgloss.NewStyle().Foreground(sprout)
	emberS    = lipgloss.NewStyle().Foreground(ember)
	honeyS    = lipgloss.NewStyle().Foreground(honey)
	codeStyle = lipgloss.NewStyle().Background(codeBg).Foreground(bark)
	grepHit   = lipgloss.NewStyle().Background(grepHitBg).Foreground(honey).Bold(true)
)

var (
	protectedBranches = []string{"main", "master"}
)

// setProtectedBranches mirrors the git policy into the preview so a push to a
// protected branch is visibly called out before approval.
func setProtectedBranches(branches []string) {
	if len(branches) == 0 {
		protectedBranches = nil
		return
	}
	protectedBranches = append([]string(nil), branches...)
}

func isProtectedBranch(name string) bool {
	name = strings.TrimSpace(name)
	for _, branch := range protectedBranches {
		if strings.TrimSpace(branch) == name {
			return true
		}
	}
	return false
}

// confirmLines lists every tool argument so nothing is approved unseen.
func confirmLines(name string, raw json.RawMessage) []string {
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		return []string{sanitize(string(raw))}
	}
	keys := make([]string, 0, len(args))
	for key := range args {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var lines []string
	for _, key := range keys {
		value := fmt.Sprint(args[key])
		if list, ok := args[key].([]any); ok {
			parts := make([]string, len(list))
			for i, item := range list {
				parts[i] = fmt.Sprint(item)
			}
			value = strings.Join(parts, ", ")
		}
		if (name == "write_file" || name == "readme_generate") && key == "content" {
			value = fmt.Sprintf("%d lines", strings.Count(strings.TrimSuffix(value, "\n"), "\n")+1)
		}
		lines = append(lines, strings.Split(sanitize(key+": "+value), "\n")...)
	}
	if name == "git_push" {
		if branch, ok := args["branch"].(string); ok && isProtectedBranch(branch) {
			lines = append(lines, "! protected branch")
		}
	}
	return lines
}

// confirmTool asks for approval in one-shot mode. all means stop asking for
// the rest of this run, and tool means stop asking for this tool only.
func confirmTool(ctx context.Context, application *app, req confirmRequest) (allow, all, tool bool) {
	if !isInteractive() {
		return false, false, false
	}
	fmt.Println(renderPreview(ctx, application, req.tool, req.args, termWidth()))
	fmt.Print("  Allow? " + furS.Render("[y]es / [t]ool / [a]ll / [N]o "))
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
	body := append([]string{earB.Render(title)}, lines...)
	fmt.Println(lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).BorderForeground(ear).
		Padding(0, 1).MarginLeft(2).
		Width(min(termWidth()-6, 96)).Render(strings.Join(body, "\n")))
}

// confirm asks a yes/no question. Anything but an explicit yes, including a
// non-interactive terminal, means no.
func confirm(ctx context.Context, question string) bool {
	if !isInteractive() {
		return false
	}
	fmt.Print(question + " " + furS.Render("[y/N] "))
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
	fmt.Print(clearLine + "  " + earB.Render(spinnerFrames[frame%len(spinnerFrames)]) +
		furS.Render(" thinking… ctrl+c to stop"))
}

func printSystem(message string) {
	fmt.Println(furS.Render(message))
}

func printSuccess(message string) {
	fmt.Println(sproutS.Render("✓ " + message))
}

func printError(message string) {
	fmt.Fprintln(os.Stderr, emberS.Render("✗ ")+logger.RedactString(message))
	if mentionsKey(message) {
		fmt.Fprintln(os.Stderr, furS.Render("  to set or replace the key: koala auth"))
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
