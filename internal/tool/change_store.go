package tool

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/git"
)

// maxStoredChanges keeps a few recent transactions available for rollback
// without growing the process forever.
const maxStoredChanges = 5

// changeSnapshot is everything needed to undo one transaction. A nil content
// in before means the file did not exist.
type changeSnapshot struct {
	before  map[string]*string
	renames [][2]string
	created []string
}

// ChangeStore keeps the latest successful transactions so run_checks and the
// TUI can undo them after a failed verification.
type ChangeStore struct {
	mu      sync.Mutex
	seq     int
	entries map[string]*changeSnapshot
	order   []string
}

// NewChangeStore constructs an empty store.
func NewChangeStore() *ChangeStore {
	return &ChangeStore{entries: make(map[string]*changeSnapshot)}
}

// save records a snapshot and returns its rollback token.
func (s *ChangeStore) save(snapshot *changeSnapshot) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	token := fmt.Sprintf("changes-%d", s.seq)
	s.entries[token] = snapshot
	s.order = append(s.order, token)
	for len(s.order) > maxStoredChanges {
		delete(s.entries, s.order[0])
		s.order = s.order[1:]
	}
	return token
}

// LastToken returns the newest rollback token, or "" when nothing was applied.
func (s *ChangeStore) LastToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.order) == 0 {
		return ""
	}
	return s.order[len(s.order)-1]
}

// paths lists the files a rollback of token would touch.
func (s *ChangeStore) paths(token string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var paths []string
	if snapshot, ok := s.entries[token]; ok {
		for path := range snapshot.before {
			paths = append(paths, path)
		}
		for _, rename := range snapshot.renames {
			paths = append(paths, rename[1])
		}
	}
	return paths
}

// take removes and returns one snapshot.
func (s *ChangeStore) take(token string) (*changeSnapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot, ok := s.entries[token]
	if !ok {
		return nil, false
	}
	delete(s.entries, token)
	for i, entry := range s.order {
		if entry == token {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	return snapshot, true
}

// Rollback restores the files captured by token.
func (s *ChangeStore) Rollback(ctx context.Context, repoSvc *repository.Service, gitClient *git.Client, root, token string) (string, error) {
	snapshot, ok := s.take(token)
	if !ok {
		return "", fmt.Errorf("unknown rollback token %q", token)
	}
	if err := rollbackSnapshot(ctx, repoSvc, gitClient, root, snapshot); err != nil {
		return "", err
	}
	return fmt.Sprintf("Rolled back %s: restored %d files", token, len(snapshot.before)), nil
}

// rollbackSnapshot undoes renames, removes created files, and restores every
// captured body. It is used both by explicit rollback and by a failed
// transaction, so it reports every error instead of stopping at the first.
func rollbackSnapshot(ctx context.Context, repoSvc *repository.Service, gitClient *git.Client, root string, snapshot *changeSnapshot) error {
	var problems []error
	for i := len(snapshot.renames) - 1; i >= 0; i-- {
		from, to := snapshot.renames[i][0], snapshot.renames[i][1]
		if err := gitClient.Move(ctx, to, from); err != nil {
			problems = append(problems, fmt.Errorf("undo rename %s → %s: %w", to, from, err))
			restoreBody(ctx, repoSvc, root, from, snapshot.before[from], &problems)
			if _, err := repoSvc.ReadFile(ctx, root, to); err == nil {
				if delErr := repoSvc.DeleteFile(ctx, root, to); delErr != nil {
					problems = append(problems, delErr)
				}
			}
		}
	}
	for _, path := range snapshot.created {
		if _, err := repoSvc.ReadFile(ctx, root, path); err != nil {
			continue
		}
		if err := repoSvc.DeleteFile(ctx, root, path); err != nil {
			problems = append(problems, err)
		}
	}
	for path, body := range snapshot.before {
		if body == nil {
			continue
		}
		restoreBody(ctx, repoSvc, root, path, body, &problems)
	}
	return errors.Join(problems...)
}
