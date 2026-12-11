// operation.go detects an unfinished merge, rebase, cherry-pick or revert.
package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// OperationKind names the unfinished operation.
type OperationKind string

// Operation kinds. The values are git subcommands, except none.
const (
	OpNone       OperationKind = ""
	OpMerge      OperationKind = "merge"
	OpRebase     OperationKind = "rebase"
	OpCherryPick OperationKind = "cherry-pick"
	OpRevert     OperationKind = "revert"
)

// Operation describes what is in progress and what its two sides are. During a
// rebase "ours" is the upstream and "theirs" the commit being replayed.
type Operation struct {
	Kind                  OperationKind
	Ours, Theirs          string // commit hashes
	OursLabel, TheirLabel string
	// Branch is the branch being merged into or rebased; Source is the one
	// being merged, when known.
	Branch, Source string
	Step, Total    int
}

// Progress is "3/7" during a rebase, otherwise empty.
func (o Operation) Progress() string {
	if o.Total == 0 {
		return ""
	}
	return fmt.Sprintf("%d/%d", o.Step, o.Total)
}

// gitFile reads a file of the git directory, which for a linked worktree is
// the one named by its "gitdir:" file.
func (c *Client) gitFile(ctx context.Context, name string) (string, bool) {
	path, err := c.GitPath(ctx, name)
	if err != nil {
		return "", false
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(c.repoRoot, path)
	}
	data, err := os.ReadFile(path) //nolint:gosec // a fixed name inside the git directory
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(data)), true
}

// OperationState reports the operation in progress.
func (c *Client) OperationState(ctx context.Context) (Operation, error) {
	if _, err := c.GitPath(ctx, "HEAD"); err != nil {
		return Operation{}, err
	}
	branch, err := c.CurrentBranch(ctx)
	if err != nil {
		return Operation{}, err
	}
	head, _ := c.ResolveRef(ctx, "HEAD")
	op := Operation{Branch: branch, Ours: head}
	for _, dir := range []string{"rebase-merge", "rebase-apply"} {
		if name, ok := c.gitFile(ctx, dir+"/head-name"); ok {
			c.rebaseState(ctx, &op, dir, name)
			return op, nil
		}
	}
	for _, found := range []struct {
		file string
		kind OperationKind
	}{{"MERGE_HEAD", OpMerge}, {"CHERRY_PICK_HEAD", OpCherryPick}, {"REVERT_HEAD", OpRevert}} {
		if sha, ok := c.gitFile(ctx, found.file); ok {
			op.Kind, op.Theirs = found.kind, firstField(sha)
			c.labelSides(ctx, &op)
			return op, nil
		}
	}
	return Operation{}, nil
}

func firstField(text string) string {
	first, _, _ := strings.Cut(text, "\n")
	return strings.TrimSpace(first)
}

func short(sha string) string { return sha[:min(len(sha), 7)] }

func (c *Client) labelSides(ctx context.Context, op *Operation) {
	op.OursLabel = op.Branch + " (current)"
	if op.Branch == "" {
		op.OursLabel = "HEAD " + short(op.Ours)
	}
	switch op.Kind {
	case OpMerge:
		message, _ := c.gitFile(ctx, "MERGE_MSG")
		if _, rest, ok := strings.Cut(firstField(message), "'"); ok {
			op.Source, _, _ = strings.Cut(rest, "'")
		}
		op.TheirLabel = op.Source + " (incoming)"
		if op.Source == "" {
			op.Source = short(op.Theirs)
			op.TheirLabel = "commit " + op.Source + " (incoming)"
		}
	case OpCherryPick:
		op.TheirLabel = "picked commit " + short(op.Theirs)
	case OpRevert:
		op.TheirLabel = "revert of " + short(op.Theirs)
	}
}

func (c *Client) rebaseState(ctx context.Context, op *Operation, dir, headName string) {
	op.Kind = OpRebase
	op.Branch = strings.TrimPrefix(headName, "refs/heads/")
	stepFile, totalFile := "msgnum", "end"
	if dir == "rebase-apply" {
		stepFile, totalFile = "next", "last"
	}
	number := func(name string) int {
		text, _ := c.gitFile(ctx, dir+"/"+name)
		n, _ := strconv.Atoi(text)
		return n
	}
	op.Step, op.Total = number(stepFile), number(totalFile)
	if sha, ok := c.gitFile(ctx, "REBASE_HEAD"); ok {
		op.Theirs = firstField(sha)
	}
	onto, _ := c.gitFile(ctx, dir+"/onto")
	name := short(onto)
	if checkHash(onto) == nil {
		out, _, err := c.run(ctx, "for-each-ref", "--points-at", onto, "refs/heads", "refs/remotes", "--format=%(refname:short)")
		if first := firstField(out); err == nil && first != "" {
			name = first
		}
	}
	op.OursLabel = name + " (upstream)"
	op.TheirLabel = "your commit " + short(op.Theirs)
}
