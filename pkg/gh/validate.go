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
	"--rebase": true, "--delete-branch": true, "--search": true,
	"--repo": true, "--body-file": true,
}

// apiPathPattern limits gh api reads to comments and changed files.
var apiPathPattern = regexp.MustCompile(`^repos/[^/]+/[^/]+/((pulls|issues)/\d+/comments|pulls/\d+/files)$`)

// reviewPathPattern is the only endpoint that may be written with gh api.
var reviewPathPattern = regexp.MustCompile(`^repos/[^/]+/[^/]+/pulls/\d+/reviews$`)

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

type apiCall struct {
	path, method, input string
}

// validateAPI allows GET on the read paths, and POST of a stdin body to the
// reviews endpoint. Nothing else.
func validateAPI(args []string) error {
	call, err := parseAPI(args)
	if err != nil {
		return err
	}
	read := call.method == "GET" && call.input == "" && apiPathPattern.MatchString(call.path)
	review := call.method == "POST" && call.input == "-" && reviewPathPattern.MatchString(call.path)
	if !read && !review {
		return fmt.Errorf("%w: gh api %s %q", ErrForbidden, call.method, call.path)
	}
	return nil
}

func parseAPI(args []string) (apiCall, error) {
	call := apiCall{method: "GET"}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			if call.path != "" {
				return call, fmt.Errorf("%w: too many gh api arguments", ErrForbidden)
			}
			call.path = arg
			continue
		}
		if arg == "--paginate" {
			continue
		}
		target := map[string]*string{"--method": &call.method, "--input": &call.input}[arg]
		if target == nil || i+1 >= len(args) {
			return call, fmt.Errorf("%w: gh api flag %s", ErrForbidden, arg)
		}
		i++
		*target = strings.ToUpper(args[i])
	}
	return call, nil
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
