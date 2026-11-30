-- sessions stores one active conversation per repository. Archiving keeps the
-- history for audit purposes while allowing a fresh session to start.
CREATE TABLE sessions (
    id          TEXT PRIMARY KEY,
    repo_root   TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    started_at  INTEGER NOT NULL,
    archived_at INTEGER
);

-- A partial index enforces "one active session per repository" while still
-- allowing any number of archived sessions.
CREATE UNIQUE INDEX idx_sessions_one_active_per_repo
    ON sessions (repo_root)
    WHERE status = 'active';

CREATE INDEX idx_sessions_repo_started
    ON sessions (repo_root, started_at DESC);

CREATE TABLE messages (
    id            TEXT PRIMARY KEY,
    session_id    TEXT NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
    role          TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
    content       TEXT NOT NULL,
    input_tokens  INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    created_at    INTEGER NOT NULL
);

CREATE INDEX idx_messages_session_created
    ON messages (session_id, created_at);

-- tool_calls is populated from M3 onward. The table exists now so the schema
-- is stable and sessions can be audited later.
CREATE TABLE tool_calls (
    id         TEXT PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
    message_id TEXT REFERENCES messages (id) ON DELETE SET NULL,
    name       TEXT NOT NULL,
    args       TEXT NOT NULL DEFAULT '{}',
    status     TEXT NOT NULL,
    result     TEXT,
    created_at INTEGER NOT NULL
);

CREATE INDEX idx_tool_calls_session_created
    ON tool_calls (session_id, created_at);
