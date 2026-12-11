-- actions journals every state-changing tool call so it can be undone.
CREATE TABLE actions (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    repo_root  TEXT NOT NULL,
    session_id TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    tool       TEXT NOT NULL,
    action     TEXT NOT NULL DEFAULT '',
    summary    TEXT NOT NULL,
    kind       TEXT NOT NULL CHECK (kind IN ('action', 'undo', 'remote')),
    undo_data  TEXT NOT NULL DEFAULT '{}',
    undone_at  INTEGER,
    undone_by  INTEGER
);

CREATE INDEX idx_actions_repo ON actions (repo_root, id DESC);
