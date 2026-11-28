-- Engine-routed chat (ADR-0156).
--
-- A conversation is scoped: `global` reads across projects, `workshop` is the
-- limited-write global surface, and `project` is bound to one project. The
-- model never chooses operations; `intent` records the deterministic route the
-- engine selected, and `sources`/`citations` are the evidence the reply used.
CREATE TABLE IF NOT EXISTS conversations (
    id          TEXT PRIMARY KEY,
    project_id  TEXT,
    scope       TEXT NOT NULL CHECK (scope IN ('global','workshop','project')),
    title       TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    CHECK ((scope = 'project' AND project_id IS NOT NULL) OR
           (scope <> 'project' AND project_id IS NULL))
);

CREATE INDEX IF NOT EXISTS idx_conversations_scope
    ON conversations(scope, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_conversations_project
    ON conversations(project_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS chat_messages (
    id                TEXT PRIMARY KEY,
    conversation_id   TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    role              TEXT NOT NULL CHECK (role IN ('user','assistant','system')),
    content           TEXT NOT NULL,
    intent            TEXT NOT NULL DEFAULT '',
    route_note        TEXT NOT NULL DEFAULT '',
    model             TEXT NOT NULL DEFAULT '',
    prompt_tokens     INTEGER NOT NULL DEFAULT 0 CHECK (prompt_tokens >= 0),
    completion_tokens INTEGER NOT NULL DEFAULT 0 CHECK (completion_tokens >= 0),
    created_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE INDEX IF NOT EXISTS idx_chat_messages_conversation
    ON chat_messages(conversation_id, created_at ASC, id ASC);

-- The engine-selected source list for one assistant message. `source_id` is
-- the model-facing label (S1, S2, …); `ref` is the stable Athanor reference.
CREATE TABLE IF NOT EXISTS chat_sources (
    id          TEXT PRIMARY KEY,
    message_id  TEXT NOT NULL REFERENCES chat_messages(id) ON DELETE CASCADE,
    source_id   TEXT NOT NULL,
    kind        TEXT NOT NULL,
    ref         TEXT NOT NULL DEFAULT '',
    label       TEXT NOT NULL DEFAULT '',
    content     TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (message_id, source_id)
);

CREATE INDEX IF NOT EXISTS idx_chat_sources_message
    ON chat_sources(message_id, source_id);

-- Only citations the engine validated against its own source list are stored.
CREATE TABLE IF NOT EXISTS chat_citations (
    id          TEXT PRIMARY KEY,
    message_id  TEXT NOT NULL REFERENCES chat_messages(id) ON DELETE CASCADE,
    source_id   TEXT NOT NULL,
    kind        TEXT NOT NULL,
    ref         TEXT NOT NULL DEFAULT '',
    label       TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (message_id, source_id)
);

CREATE INDEX IF NOT EXISTS idx_chat_citations_message
    ON chat_citations(message_id, source_id);
