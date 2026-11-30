package session

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/aldzikra/koala/pkg/utils"
)

// Repository is the SQLite data-access layer for sessions and messages.
type Repository struct {
	db *sql.DB
}

// NewRepository wraps an already migrated database handle.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// Active returns the active session for repoRoot. The bool is false when no
// active session exists.
func (r *Repository) Active(ctx context.Context, repoRoot string) (Session, bool, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, repo_root, status, started_at, archived_at
		FROM sessions
		WHERE repo_root = ? AND status = 'active'
		LIMIT 1`, repoRoot)

	sess, err := scanSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, fmt.Errorf("session: load active session: %w", err)
	}
	return sess, true, nil
}

// Create inserts a new active session for repoRoot. If a concurrent call has
// already created one, the existing active session is returned instead.
func (r *Repository) Create(ctx context.Context, repoRoot string) (Session, error) {
	now := time.Now().UTC()
	candidate := Session{
		ID:        utils.NewID("ses"),
		RepoRoot:  repoRoot,
		Status:    StatusActive,
		StartedAt: now,
	}

	_, err := r.db.ExecContext(ctx, `
		INSERT INTO sessions (id, repo_root, status, started_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT DO NOTHING`,
		candidate.ID, candidate.RepoRoot, candidate.Status, millis(candidate.StartedAt))
	if err != nil {
		return Session{}, fmt.Errorf("session: create session: %w", err)
	}

	active, ok, err := r.Active(ctx, repoRoot)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		return Session{}, errors.New("session: active session missing after create")
	}
	return active, nil
}

// ArchiveActive archives the active session for repoRoot. It is a no-op when
// the repository has no active session.
func (r *Repository) ArchiveActive(ctx context.Context, repoRoot string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE sessions
		SET status = 'archived', archived_at = ?
		WHERE repo_root = ? AND status = 'active'`,
		millis(time.Now().UTC()), repoRoot)
	if err != nil {
		return fmt.Errorf("session: archive active session: %w", err)
	}
	return nil
}

// Messages returns the session history ordered by creation time.
func (r *Repository) Messages(ctx context.Context, sessionID string) ([]Message, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, session_id, role, content, input_tokens, output_tokens, created_at
		FROM messages
		WHERE session_id = ?
		ORDER BY created_at ASC, rowid ASC`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("session: load messages: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var messages []Message
	for rows.Next() {
		var (
			message   Message
			role      string
			createdAt int64
		)
		if err := rows.Scan(
			&message.ID,
			&message.SessionID,
			&role,
			&message.Content,
			&message.InputTokens,
			&message.OutputTokens,
			&createdAt,
		); err != nil {
			return nil, fmt.Errorf("session: scan message: %w", err)
		}
		message.Role = Role(role)
		message.CreatedAt = fromMillis(createdAt)
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("session: iterate messages: %w", err)
	}
	return messages, nil
}

// Append stores messages atomically.
func (r *Repository) Append(ctx context.Context, sessionID string, messages ...Message) error {
	if len(messages) == 0 {
		return nil
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("session: begin append: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, message := range messages {
		if message.SessionID == "" {
			message.SessionID = sessionID
		}
		if message.SessionID != sessionID {
			return fmt.Errorf("session: message belongs to %q, expected %q", message.SessionID, sessionID)
		}
		createdAt := message.CreatedAt
		if createdAt.IsZero() {
			createdAt = time.Now().UTC()
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO messages (id, session_id, role, content, input_tokens, output_tokens, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			message.ID, message.SessionID, message.Role, message.Content,
			message.InputTokens, message.OutputTokens, millis(createdAt),
		); err != nil {
			return fmt.Errorf("session: insert message: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("session: commit append: %w", err)
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSession(row rowScanner) (Session, error) {
	var (
		sess       Session
		status     string
		startedAt  int64
		archivedAt sql.NullInt64
	)
	if err := row.Scan(&sess.ID, &sess.RepoRoot, &status, &startedAt, &archivedAt); err != nil {
		return Session{}, err
	}
	sess.Status = Status(status)
	sess.StartedAt = fromMillis(startedAt)
	if archivedAt.Valid {
		archived := fromMillis(archivedAt.Int64)
		sess.ArchivedAt = &archived
	}
	return sess, nil
}
