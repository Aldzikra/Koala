// journal_scope.go says which state each tool call may change, so the recorder
// knows what to compare and which actions only exist on the remote.
package tool

import (
	"encoding/json"
	"strings"
)

// journalScope is what to snapshot around one tool call.
type journalScope struct {
	action             string
	refs, index, stash bool
	// onlyDeleted keeps just the branches the call removed; the other ref
	// moves of a cleanup come from the remote and are not ours to revert.
	onlyDeleted bool
	files       []string
	dirs        []string
	// remote is the manual advice for an effect that left this machine.
	remote string
}

func (s journalScope) local() bool {
	return s.refs || s.index || s.stash || len(s.files) > 0 || len(s.dirs) > 0
}

var remoteAdvice = map[string]string{
	"git_push":   "revert the commit and push again",
	"git_pull":   "undo by hand: inspect git log and revert the merged commits",
	"git_fetch":  "nothing to revert: only remote-tracking branches changed",
	"pr_create":  "close the pull request on GitHub",
	"pr_merge":   "open a revert pull request on GitHub",
	"pr_ready":   "convert the pull request back to draft on GitHub",
	"pr_comment": "edit or delete the comment on GitHub",
	"run_rerun":  "cancel the run on GitHub",
	"cleanup":    "push the branch again from the restored local branch",
}

type journalArgs struct {
	Action     string   `json:"action"`
	Sub        string   `json:"sub"`
	Mode       string   `json:"mode"`
	Path       string   `json:"path"`
	OutputPath string   `json:"output_path"`
	Changes    []Change `json:"changes"`
}

// scopeOf returns the zero scope for calls that change nothing.
func scopeOf(name string, raw json.RawMessage, store *ChangeStore) journalScope {
	in := decodeArgsLenient[journalArgs](raw)
	in.Action, in.Sub = strings.TrimSpace(in.Action), strings.TrimSpace(in.Sub)
	switch name {
	case "git_add":
		return journalScope{index: true}
	case "git_commit":
		return journalScope{refs: true}
	case "git_switch":
		return journalScope{refs: true}
	case "git_stash":
		return journalScope{action: in.Action, stash: true}
	case "git_push", "git_pull", "git_fetch":
		return journalScope{remote: remoteAdvice[name]}
	case "git_ops":
		return gitOpsScope(in)
	case "github_ops":
		return githubScope(in.Action)
	case "pr_review":
		if in.Action == "submit" {
			return journalScope{action: in.Action, remote: "dismiss or delete the review on GitHub"}
		}
		return journalScope{}
	case "security_check":
		return securityScope(in.Action)
	default:
		return fileScope(name, raw, in, store)
	}
}

func gitOpsScope(in journalArgs) journalScope {
	scope := journalScope{action: in.Action}
	switch in.Action {
	case "stage_hunks", "unstage":
		scope.index = true
	case "semantic_commit":
		scope.refs = true
	case "branch":
		scope.action, scope.refs = in.Action+" "+in.Sub, in.Sub != "" && in.Sub != "list"
	case "stash":
		scope.action = in.Action + " " + in.Sub
		scope.stash = in.Sub == "push" || in.Sub == "pop" || in.Sub == "drop" || in.Sub == "apply"
	case "reset":
		// The reset handler journals itself: it needs the backup refs and the
		// stash commit, which a plain snapshot cannot express.
		return journalScope{}
	}
	return scope
}

func githubScope(action string) journalScope {
	scope := journalScope{action: action, remote: remoteAdvice[action]}
	switch action {
	case "pr_merge":
		scope.refs, scope.onlyDeleted = true, true
	case "branch_cleanup", "branch_cleanup_all":
		scope.refs, scope.onlyDeleted, scope.remote = true, true, remoteAdvice["cleanup"]
	}
	return scope
}

func securityScope(action string) journalScope {
	switch action {
	case "fix_gitignore":
		return journalScope{action: action, files: []string{".gitignore"}}
	case "untrack":
		return journalScope{action: action, files: []string{".gitignore"}, index: true}
	}
	return journalScope{}
}

// fileScope covers the tools that write files.
func fileScope(name string, raw json.RawMessage, in journalArgs, store *ChangeStore) journalScope {
	switch name {
	case "write_file", "edit_file":
		return journalScope{files: []string{in.Path}}
	case "apply_changes":
		return changesScope(raw, in.Changes, store)
	case "docs_generate":
		if strings.EqualFold(strings.TrimSpace(in.Mode), "write") {
			return changesScope(raw, in.Changes, store)
		}
	case "readme_generate":
		if strings.TrimSpace(in.Mode) == "write" {
			path := strings.TrimSpace(in.OutputPath)
			if path == "" {
				path = "README.md"
			}
			return journalScope{action: "write", files: []string{path}}
		}
	case "workflow_generate":
		if strings.TrimSpace(in.Mode) == "write" {
			return journalScope{action: "write", dirs: []string{".github/workflows"}}
		}
	}
	return journalScope{}
}

func changesScope(raw json.RawMessage, changes []Change, store *ChangeStore) journalScope {
	scope := journalScope{}
	for _, c := range changes {
		scope.files = append(scope.files, c.Path)
		if c.To != "" {
			scope.files = append(scope.files, c.To)
			scope.index = true
		}
	}
	if token := strings.TrimSpace(decodeArgsLenient[applyChangesArgs](raw).Rollback); token != "" {
		scope.action, scope.index = "rollback", true
		scope.files = append(scope.files, store.paths(token)...)
	}
	return scope
}
