package gitsec

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/aldzikra/koala/pkg/git"
)

type auditor struct {
	client   *git.Client
	opts     Options
	findings []Finding
}

type check func(context.Context) error

// Audit runs the checks of opts.Scope and returns findings, worst first.
func Audit(ctx context.Context, c *git.Client, opts Options) ([]Finding, error) {
	a := &auditor{client: c, opts: opts}
	for _, run := range a.checks() {
		if err := run(ctx); err != nil {
			return nil, fmt.Errorf("security audit: %w", err)
		}
	}
	sort.SliceStable(a.findings, func(i, j int) bool {
		return a.findings[i].Severity > a.findings[j].Severity
	})
	return a.findings, nil
}

func (a *auditor) checks() []check {
	switch a.opts.Scope {
	case ScopeGuard:
		list := []check{a.unignored, a.stagedFiles, a.stagedContent}
		if a.opts.Worktree {
			list = append(list, a.worktreeContent)
		}
		return list
	case ScopeStaged:
		return []check{a.stagedFiles, a.stagedContent}
	}
	list := []check{a.tracked, a.unignored, a.stagedContent, a.gitignore, a.config}
	if a.opts.History {
		list = append(list, a.history)
	}
	return list
}

// add records a finding, downgrading it when the path is allowed on purpose.
func (a *auditor) add(f Finding) {
	if f.Path != "" && Allowed(f.Path, a.opts.AllowPaths) {
		f.Severity = Info
		f.Detail = "allowed by security.allow_paths: " + f.Detail
		f.Fix = "remove it from security.allow_paths to report it again"
	}
	a.findings = append(a.findings, f)
}

// read returns a working-tree file for the content rules.
func (a *auditor) read(file string) (string, bool) {
	full := filepath.Join(a.client.Root(), filepath.FromSlash(file))
	info, err := os.Lstat(full)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return "", false
	}
	data, err := os.ReadFile(full) //nolint:gosec // path listed by git inside the repository
	return string(data), err == nil
}

func (a *auditor) tracked(ctx context.Context) error {
	files, err := a.client.TrackedFiles(ctx)
	if err != nil {
		return err
	}
	for _, file := range files {
		if !IsSensitive(file, a.read) {
			continue
		}
		fix := "security_check untrack removes it from git and keeps the file"
		detail := "secret file is tracked by git"
		if a.client.OnRemote(ctx, file) {
			detail += " and has been pushed"
			fix = "rotate the key now, then run security_check untrack"
		}
		a.add(Finding{Kind: TrackedSecretFile, Severity: Critical, Path: file, Detail: detail, Fix: fix})
	}
	return nil
}

func (a *auditor) unignored(ctx context.Context) error {
	files, err := a.client.UntrackedFiles(ctx)
	if err != nil {
		return err
	}
	for _, file := range files {
		if !IsSensitive(file, a.read) {
			continue
		}
		a.add(Finding{
			Kind: UnignoredSecretFile, Severity: Critical, Path: file,
			Detail: "secret file is not ignored; git add . would commit it",
			Fix:    "security_check fix_gitignore adds it to .gitignore",
		})
	}
	return nil
}

func (a *auditor) stagedFiles(ctx context.Context) error {
	files, err := a.client.StagedFiles(ctx)
	if err != nil {
		return err
	}
	for _, file := range files {
		if IsSensitive(file, a.read) {
			a.add(Finding{
				Kind: TrackedSecretFile, Severity: Critical, Path: file,
				Detail: "secret file is staged",
				Fix:    "security_check untrack removes it from git and keeps the file",
			})
		}
	}
	return nil
}
