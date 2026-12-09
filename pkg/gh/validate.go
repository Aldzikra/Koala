// validate.go keeps every gh invocation on a small, explicit allowlist.
package gh

import (
	"fmt"
	"regexp"
	"strings"
)

var allowedSubcommands = map[string]map[string]bool{
	"auth":     {"status": true},
	"repo":     {"view": true},
	"pr":       {"create": true, "view": true, "list": true, "checks": true, "diff": true, "merge": true, "comment": true, "ready": true},
	"run":      {"list": true, "view": true, "rerun": true, "watch": true},
	"workflow": {"list": true, "view": true},
}

var allowedFlags = map[string]bool{
	"--json": true, "--limit": true, "--state": true, "--head": true,
	"--base": true, "--author": true, "--label": true, "--title": true,
	"--body": true, "--draft": true, "--reviewer": true, "--assignee": true,
	"--method": true, "--paginate": true, "--exit-status": true,
	"--log-failed": true, "--failed": true, "--branch": true,
	"--workflow": true, "--interval": true, "--squash": true, "--merge": true,
	"--rebase": true, "--delete-branch": true,
}

// apiPathPattern limits gh api to read-only review and discussion comments.
var apiPathPattern = regexp.MustCompile(`^repos/[^/]+/[^/]+/(pulls|issues)/\d+/comments$`)

func validateArgs(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: empty command", ErrForbidden)
	}
	sub := args[0]
	if sub == "api" {
		return validateAPI(args[1:])
	}
	allowed, ok := allowedSubcommands[sub]
	if !ok {
		return fmt.Errorf("%w: gh %s", ErrForbidden, sub)
	}
	if len(args) < 2 || !allowed[args[1]] {
		return fmt.Errorf("%w: gh %s", ErrForbidden, sub)
	}
	if sub == "run" && args[1] == "watch" && !hasFlag(args[2:], "--exit-status") {
		return fmt.Errorf("%w: gh run watch must be non-interactive with --exit-status", ErrForbidden)
	}
	return validateFlags(args[2:])
}

func validateAPI(args []string) error {
	path, err := apiPath(args)
	if err != nil {
		return err
	}
	if !apiPathPattern.MatchString(path) {
		return fmt.Errorf("%w: gh api path %q", ErrForbidden, path)
	}
	return nil
}

func apiPath(args []string) (string, error) {
	var path string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			if path != "" {
				return "", fmt.Errorf("%w: too many gh api arguments", ErrForbidden)
			}
			path = arg
			continue
		}
		name, value, hasValue := strings.Cut(arg, "=")
		switch name {
		case "--paginate":
		case "--method":
			if !hasValue {
				if i+1 >= len(args) {
					return "", fmt.Errorf("%w: gh api --method needs a value", ErrForbidden)
				}
				i++
				value = args[i]
			}
			if !strings.EqualFold(strings.TrimSpace(value), "GET") {
				return "", fmt.Errorf("%w: gh api only allows GET", ErrForbidden)
			}
		default:
			return "", fmt.Errorf("%w: gh api flag %s", ErrForbidden, name)
		}
	}
	return path, nil
}

func validateFlags(args []string) error {
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			continue
		}
		name, _, _ := strings.Cut(arg, "=")
		if !allowedFlags[name] {
			return fmt.Errorf("%w: gh flag %s", ErrForbidden, name)
		}
	}
	return nil
}

func hasFlag(args []string, name string) bool {
	for _, arg := range args {
		if arg == name || strings.HasPrefix(arg, name+"=") {
			return true
		}
	}
	return false
}
