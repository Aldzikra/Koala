package app

import (
	"context"
	"path/filepath"

	"github.com/aldzikra/koala/internal/cli/render"
	"github.com/aldzikra/koala/internal/version"
	"github.com/aldzikra/koala/pkg/git"
)

// Welcome renders the first screen for the current repository.
func (a *App) Welcome(ctx context.Context) string {
	info := render.WelcomeInfo{
		Version:  version.Version,
		Provider: a.Cfg.Active().Name,
		Model:    a.Cfg.Active().Model,
	}
	if branch, err := git.New(a.RepoRoot).CurrentBranch(ctx); err == nil && branch != "" {
		info.Repo = filepath.Base(a.RepoRoot)
		info.Branch = branch
	}
	return render.Welcome(info, TermWidth())
}
