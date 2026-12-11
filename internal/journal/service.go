package journal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Retention: an entry is dropped once it is past either limit.
const (
	maxEntries = 200
	maxAge     = 30 * 24 * time.Hour
)

// ErrNotFound means the repository has no entry with that id.
var ErrNotFound = errors.New("journal: no such entry")

// Service records and reads journal entries and their saved file bodies.
type Service struct {
	repo *Repository
	dir  string
	// Session names the active session of a repository; nil leaves it empty.
	Session func(ctx context.Context, repoRoot string) string
	now     func() time.Time
}

// NewService stores bodies under dir; an empty dir means ~/.koala/undo.
func NewService(repo *Repository, dir string) *Service {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = os.TempDir()
		}
		dir = filepath.Join(home, ".koala", "undo")
	}
	return &Service{repo: repo, dir: dir, now: time.Now}
}

func (s *Service) entryDir(repoRoot string, id int64) string {
	sum := sha256.Sum256([]byte(repoRoot))
	return filepath.Join(s.dir, hex.EncodeToString(sum[:8]), strconv.FormatInt(id, 10))
}

// Record stores one entry with its file bodies, then applies retention.
func (s *Service) Record(ctx context.Context, e Entry, blobs map[string][]byte) (int64, error) {
	e.CreatedAt = s.now()
	if s.Session != nil {
		e.SessionID = s.Session(ctx, e.RepoRoot)
	}
	id, err := s.repo.insert(ctx, e)
	if err != nil {
		return 0, err
	}
	if err := s.saveBlobs(e.RepoRoot, id, blobs); err != nil {
		e.Data.Undoable, e.Data.Reason = false, "the previous content could not be saved"
		return id, errors.Join(err, s.UpdateData(ctx, id, e.Data))
	}
	return id, s.prune(ctx, e.RepoRoot)
}

func (s *Service) saveBlobs(repoRoot string, id int64, blobs map[string][]byte) error {
	if len(blobs) == 0 {
		return nil
	}
	dir := s.entryDir(repoRoot, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("journal: create undo directory: %w", err)
	}
	for name, body := range blobs {
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(name)), body, 0o600); err != nil {
			return fmt.Errorf("journal: save undo data: %w", err)
		}
	}
	return nil
}

// Blob reads a body saved with an entry.
func (s *Service) Blob(repoRoot string, id int64, name string) ([]byte, error) {
	root, err := os.OpenRoot(s.entryDir(repoRoot, id))
	if err != nil {
		return nil, fmt.Errorf("journal: saved content is gone: %w", err)
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(filepath.Base(name))
}

// List returns the newest entries of a repository, newest first.
func (s *Service) List(ctx context.Context, repoRoot string, limit int) ([]Entry, error) {
	if limit <= 0 || limit > maxEntries {
		limit = maxEntries
	}
	return s.repo.query(ctx, selectEntries+"WHERE repo_root = ? ORDER BY id DESC LIMIT ?", repoRoot, limit)
}

// Get returns one entry of a repository.
func (s *Service) Get(ctx context.Context, repoRoot string, id int64) (Entry, error) {
	entries, err := s.repo.query(ctx, selectEntries+"WHERE repo_root = ? AND id = ?", repoRoot, id)
	if err != nil {
		return Entry{}, err
	}
	if len(entries) == 0 {
		return Entry{}, fmt.Errorf("%w: #%d", ErrNotFound, id)
	}
	return entries[0], nil
}

// MarkUndone marks an entry reverted by the entry with id by.
func (s *Service) MarkUndone(ctx context.Context, id, by int64) error {
	return s.repo.exec(ctx, "UPDATE actions SET undone_at = ?, undone_by = ? WHERE id = ?",
		s.now().UnixMilli(), by, id)
}

// Reactivate clears the undone mark after a redo.
func (s *Service) Reactivate(ctx context.Context, id int64) error {
	return s.repo.exec(ctx, "UPDATE actions SET undone_at = NULL, undone_by = NULL WHERE id = ?", id)
}

// UpdateData replaces the undo data of an entry.
func (s *Service) UpdateData(ctx context.Context, id int64, change Change) error {
	data, err := json.Marshal(change)
	if err != nil {
		return fmt.Errorf("journal: encode: %w", err)
	}
	return s.repo.exec(ctx, "UPDATE actions SET undo_data = ? WHERE id = ?", string(data), id)
}

// CountUndoable counts what the session can still undo.
func (s *Service) CountUndoable(ctx context.Context, repoRoot string) (int, error) {
	session := ""
	if s.Session != nil {
		session = s.Session(ctx, repoRoot)
	}
	entries, err := s.repo.query(ctx, selectEntries+"WHERE repo_root = ? AND session_id = ?", repoRoot, session)
	count := 0
	for _, e := range entries {
		if e.Undoable() {
			count++
		}
	}
	return count, err
}

// expired matches what retention drops.
const expired = `WHERE repo_root = ? AND (created_at < ? OR id NOT IN (
	SELECT id FROM actions WHERE repo_root = ? ORDER BY id DESC LIMIT ?))`

func (s *Service) prune(ctx context.Context, repoRoot string) error {
	args := []any{repoRoot, s.now().Add(-maxAge).UnixMilli(), repoRoot, maxEntries}
	old, err := s.repo.query(ctx, selectEntries+expired, args...)
	if err != nil {
		return err
	}
	for _, e := range old {
		if err := os.RemoveAll(s.entryDir(repoRoot, e.ID)); err != nil {
			return fmt.Errorf("journal: prune: %w", err)
		}
	}
	return s.repo.exec(ctx, "DELETE FROM actions "+expired, args...)
}
