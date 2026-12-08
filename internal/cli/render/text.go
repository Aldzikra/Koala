package render

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/aldzikra/koala/internal/cli/theme"
)

// WelcomeInfo is the small slice of app data the welcome banner needs.
type WelcomeInfo struct {
	Version      string
	Provider     string
	Model        string
	Repo         string
	Branch       string
	Resumed      bool
	ContextFiles []string
}

// Welcome renders the koala mascot beside the version, provider, and repo.
func Welcome(info WelcomeInfo, width int) string {
	location := "not a git repo"
	if info.Branch != "" {
		location = info.Repo + " on " + info.Branch
	}
	face := Mascot()
	room := max(width-lipgloss.Width(face[0])-6, 20)
	text := []string{
		theme.Styles.EarBold.Render("koala") + theme.Styles.EarBold.Render("  v"+strings.TrimPrefix(info.Version, "v")),
		theme.Styles.Fur.Render(Sanitize(info.Provider) + " · " + Sanitize(info.Model)),
		theme.Styles.Fur.Render(ansi.Truncate(Sanitize(location), room, "…")),
	}
	lines := make([]string, max(len(face), len(text)))
	for i := range lines {
		left := strings.Repeat(" ", lipgloss.Width(face[0]))
		if i < len(face) {
			left = face[i]
		}
		right := ""
		if i < len(text) {
			right = "   " + text[i]
		}
		lines[i] = strings.TrimRight(" "+left+right, " ")
	}
	return strings.Join(lines, "\n")
}

// User renders one user message in its own low-contrast band.
func User(text string, width int) string {
	wrapped := ansi.Wrap(Sanitize(text), max(width-4, 20), "")
	lines := strings.Split(wrapped, "\n")
	out := make([]string, 0, len(lines)+1)
	out = append(out, theme.Styles.Fur.Render("you ›"))
	for _, line := range lines {
		out = append(out, theme.Styles.User.Render(" "+line+" "))
	}
	return "\n" + strings.Join(out, "\n")
}

// HelpCommand is one command row in the help screen.
type HelpCommand struct {
	Name string
	Help string
}

// Help renders the command list and keyboard shortcuts.
func Help(commands []HelpCommand, shortcuts [][2]string) string {
	var sb strings.Builder
	for _, command := range commands {
		_, _ = fmt.Fprintf(&sb, "  %s %s\n", theme.Styles.EarBold.Render(fmt.Sprintf("%-14s", command.Name)), theme.Styles.Fur.Render(command.Help))
	}
	sb.WriteString("\n")
	for _, row := range shortcuts {
		sb.WriteString(theme.Styles.Fur.Render(fmt.Sprintf("  %-38s %s", row[0], row[1])) + "\n")
	}
	sb.WriteString("\n" + theme.Styles.Fur.Render("  API keys are saved once for every project; change them with /auth") + "\n")
	return strings.TrimSuffix(sb.String(), "\n")
}

// ErrorLine renders an error, including the hint when the message mentions an
// API key.
func ErrorLine(message string) string {
	line := theme.Styles.Ember.Render("✗ " + Sanitize(message))
	if MentionsKey(message) {
		line += "\n     " + theme.Styles.Fur.Render("to replace the key: /auth")
	}
	return line
}

// MentionsKey reports whether a message points at an API key problem.
func MentionsKey(message string) bool {
	lower := strings.ToLower(message)
	return strings.Contains(lower, "api key") || strings.Contains(lower, "x-api-key")
}

// SpinnerFrames are the ASCII frames shown while a turn is running.
var SpinnerFrames = []string{"[=    ]", "[ =   ]", "[  =  ]", "[   = ]", "[    =]", "[   = ]", "[  =  ]", "[ =   ]"}
