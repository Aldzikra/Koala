package journal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Repository is the SQLite data access of the journal.
type Repository struct{ db *sql.DB }

// NewRepository wraps an already migrated database handle.
func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

const selectEntries = `SELECT id, repo_root, session_id, created_at, tool, action, summary, kind,
	undo_data, undone_at, undone_by FROM actions `

func (r *Repository) insert(ctx context.Context, e Entry) (int64, error) {
	data, err := json.Marshal(e.Data)
	if err != nil {
		return 0, fmt.Errorf("journal: encode: %w", err)
	}
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO actions (repo_root, session_id, created_at, tool, action, summary, kind, undo_data)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		e.RepoRoot, e.SessionID, e.CreatedAt.UnixMilli(), e.Tool, e.Action, e.Summary, e.Kind, string(data))
	if err != nil {
		return 0, fmt.Errorf("journal: insert: %w", err)
	}
	return res.LastInsertId()
}

// query runs a statement built from selectEntries and a constant clause.
func (r *Repository) query(ctx context.Context, query string, args ...any) ([]Entry, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("journal: query: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var entries []Entry
	for rows.Next() {
		e, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("journal: scan: %w", err)
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func scan(rows *sql.Rows) (Entry, error) {
	var (
		e                Entry
		created          int64
		data             string
		undoneAt, undone sql.NullInt64
	)
	err := rows.Scan(&e.ID, &e.RepoRoot, &e.SessionID, &created, &e.Tool, &e.Action,
		&e.Summary, &e.Kind, &data, &undoneAt, &undone)
	if err != nil {
		return Entry{}, err
	}
	e.CreatedAt = time.UnixMilli(created)
	e.UndoneBy = undone.Int64
	if undoneAt.Valid {
		at := time.UnixMilli(undoneAt.Int64)
		e.UndoneAt = &at
	}
	if err := json.Unmarshal([]byte(data), &e.Data); err != nil {
		return Entry{}, errors.New("corrupt undo data")
	}
	return e, nil
}

func (r *Repository) exec(ctx context.Context, query string, args ...any) error {
	if _, err := r.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("journal: update: %w", err)
	}
	return nil
}
