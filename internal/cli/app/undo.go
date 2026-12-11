package app

import (
	"context"
	"database/sql"

	"github.com/aldzikra/koala/internal/config"
	"github.com/aldzikra/koala/internal/journal"
	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/internal/session"
)

// newJournal stamps entries with the repository's active session.
func newJournal(db *sql.DB, sessions *session.Service) *journal.Service {
	svc := journal.NewService(journal.NewRepository(db), "")
	svc.Session = func(ctx context.Context, repoRoot string) string {
		current, _, err := sessions.Lookup(ctx, repoRoot)
		if err != nil {
			return ""
		}
		return current.ID
	}
	return svc
}

// OpenTools builds the tool registry without an AI provider, for commands such
// as koala undo. The returned App has no assistant; close it when done.
func OpenTools(cfg *config.Config) (*App, error) {
	db, err := session.Open(cfg.DB.Path)
	if err != nil {
		return nil, err
	}
	repoRoot := ResolveRepoRoot(cfg)
	repoSvc := repository.NewService(repository.Options{})
	sessions := session.NewService(session.NewRepository(db))
	log := newJournal(db, sessions)
	_, toolSvc := buildTools(cfg, repoRoot, repoSvc, log)
	return &App{Cfg: cfg, DB: db, RepoRoot: repoRoot, Repo: repoSvc, Sessions: sessions, Tools: toolSvc, Journal: log}, nil
}
