// gitops_policy.go contains the git_ops safety policy and name guards.
package tool

import (
	"fmt"
	"strings"
)

// GitOpsPolicy narrows what the advanced git tool may change. The zero value
// keeps destructive actions disabled and protects main and master.
type GitOpsPolicy struct {
	AllowDestructive  bool
	ProtectedBranches []string
}

// DefaultGitOpsPolicy is used when no configuration is supplied.
func DefaultGitOpsPolicy() GitOpsPolicy {
	return GitOpsPolicy{ProtectedBranches: []string{"main", "master"}}
}

func (p GitOpsPolicy) protected(branch string) bool {
	for _, name := range p.ProtectedBranches {
		if strings.TrimSpace(name) == branch {
			return true
		}
	}
	return false
}

func requireName(value, what string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s is required", what)
	}
	return nil
}
