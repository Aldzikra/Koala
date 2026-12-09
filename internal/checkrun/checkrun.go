// Package checkrun turns one configured command into an argv slice without a
// shell. It rejects every metacharacter that would need an interpreter, so a
// saved command can only run the program it names.
package checkrun

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
)

var (
	// ErrEmpty means the command has no program to run.
	ErrEmpty = errors.New("command is empty")
	// ErrUnsafe means the command contains shell syntax.
	ErrUnsafe = errors.New("command contains shell syntax")
	// ErrQuote means a quote was left open.
	ErrQuote = errors.New("command has an unterminated quote")
	// ErrShell means the program itself is a shell interpreter.
	ErrShell = errors.New("shell interpreters are not allowed")
)

// deniedPrograms can never be the first argv element.
var deniedPrograms = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "fish": true, "dash": true,
	"ksh": true, "cmd": true, "cmd.exe": true, "powershell": true, "pwsh": true,
}

// Split parses a configured command into argv. It supports single and double
// quotes so arguments may contain spaces, but never pipes, redirects,
// substitutions, chaining, or newlines.
func Split(command string) ([]string, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return nil, ErrEmpty
	}
	if i := strings.IndexAny(command, ";|&><$`\n\r"); i >= 0 {
		return nil, fmt.Errorf("%w: %q is not allowed", ErrUnsafe, command[i])
	}
	args, err := tokenize(command)
	if err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return nil, ErrEmpty
	}
	program := strings.ToLower(filepath.Base(args[0]))
	if deniedPrograms[program] {
		return nil, fmt.Errorf("%w: %s", ErrShell, args[0])
	}
	return args, nil
}

// tokenize splits one already-validated command into argv, honouring quotes and
// backslash escapes but never interpreting shell syntax.
func tokenize(command string) ([]string, error) {
	var (
		args    []string
		current strings.Builder
		state   tokenState
	)
	flush := func() {
		if state.started {
			args = append(args, current.String())
			current.Reset()
			state.started = false
		}
	}
	for _, r := range command {
		if state.step(r, &current) {
			flush()
		}
	}
	if state.single || state.double || state.escaped {
		return nil, ErrQuote
	}
	flush()
	return args, nil
}

// tokenState tracks quotes and escapes across one command's characters.
type tokenState struct {
	single  bool
	double  bool
	escaped bool
	started bool
}

// step consumes one rune, writing it to current when it is part of an argument.
// It reports whether the rune ended the current argument.
func (s *tokenState) step(r rune, current *strings.Builder) bool {
	switch {
	case s.escaped:
		current.WriteRune(r)
		s.started, s.escaped = true, false
	case r == '\\' && !s.single:
		s.escaped, s.started = true, true
	case r == '\'' && !s.double:
		s.single, s.started = !s.single, true
	case r == '"' && !s.single:
		s.double, s.started = !s.double, true
	case unicode.IsSpace(r) && !s.single && !s.double:
		return true
	default:
		current.WriteRune(r)
		s.started = true
	}
	return false
}
