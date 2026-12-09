package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/cli/theme"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const pickerRows = 10

var errCancelled = errors.New("cancelled; nothing was changed")

type choice struct{ value, label string }

// picker is a filterable list.
type picker struct {
	title    string
	all      []choice
	shown    []choice
	query    string
	cursor   int
	chosen   string
	done     bool
	freeText bool // the typed text is offered as a choice too
}

// pick asks the user to choose one value. current is preselected. With
// freeText, a name that is not in the list may be typed.
func pick(title string, choices []choice, current string, freeText bool) (string, error) {
	p := &picker{title: title, all: choices, freeText: freeText}
	p.filter()
	for i, c := range p.shown {
		if c.value == current {
			p.cursor = i
		}
	}
	if _, err := tea.NewProgram(p, tea.WithOutput(os.Stderr)).Run(); err != nil {
		return "", err
	}
	if p.chosen == "" {
		return "", errCancelled
	}
	return p.chosen, nil
}

func (p *picker) Init() tea.Cmd { return nil }

func (p *picker) filter() {
	p.shown, p.cursor = nil, 0
	for _, c := range p.all {
		if strings.Contains(strings.ToLower(c.label), strings.ToLower(p.query)) {
			p.shown = append(p.shown, c)
		}
	}
	if p.freeText && p.query != "" {
		p.shown = append(p.shown, choice{p.query, "use \"" + p.query + "\""})
	}
}

func (p *picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return p, nil
	}
	count := max(len(p.shown), 1)
	switch k.String() {
	case "up", "ctrl+p", "shift+tab":
		p.cursor = (p.cursor + count - 1) % count
	case "down", "ctrl+n", "tab":
		p.cursor = (p.cursor + 1) % count
	case "enter":
		if len(p.shown) > 0 {
			p.chosen, p.done = p.shown[p.cursor].value, true
			return p, tea.Quit
		}
	case "esc", "ctrl+c":
		p.done = true
		return p, tea.Quit
	case "backspace":
		if runes := []rune(p.query); len(runes) > 0 {
			p.query = string(runes[:len(runes)-1])
			p.filter()
		}
	default:
		if k.Type == tea.KeyRunes {
			p.query += string(k.Runes)
			p.filter()
		}
	}
	return p, nil
}

func (p *picker) View() string {
	if p.done {
		return ""
	}
	out := []string{theme.Styles.EarBold.Render(p.title) + "  " + theme.Styles.Fur.Render(p.query+"▏")}
	start := max(0, min(p.cursor-pickerRows+1, len(p.shown)-pickerRows))
	for i := start; i < min(start+pickerRows, len(p.shown)); i++ {
		label := ansi.Truncate(render.Sanitize(p.shown[i].label), max(termWidth()-5, 10), "…")
		if i == p.cursor {
			out = append(out, theme.Styles.EarBold.Render(" › "+label))
		} else {
			out = append(out, "   "+label)
		}
	}
	return strings.Join(append(out, theme.Styles.Fur.Render(fmt.Sprintf(
		"   %d of %d · type to filter · ↑↓ · enter · esc", len(p.shown), len(p.all)))), "\n") + "\n"
}
