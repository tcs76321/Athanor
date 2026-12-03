-- Deterministic lessons mined from task_experiences.
--
-- A lesson is a scoped, evidence-bearing observation, not a policy change.
-- It starts proposed; a later learning pass may validate and promote it, and
-- the repertoire of techniques is never pruned by this table.
CREATE TABLE IF NOT EXISTS learning_lessons (
    id            TEXT PRIMARY KEY,
    scope         TEXT NOT NULL CHECK (scope IN ('project','global')),
    project_id    TEXT NOT NULL DEFAULT '',
    kind          TEXT NOT NULL,
    subject       TEXT NOT NULL,
    statement     TEXT NOT NULL,
    evidence_json TEXT NOT NULL DEFAULT '{}',
    samples       INTEGER NOT NULL DEFAULT 0,
    confidence    REAL NOT NULL DEFAULT 0,
    status        TEXT NOT NULL CHECK (status IN ('proposed','active','retired')),
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (scope, project_id, subject)
);

CREATE INDEX IF NOT EXISTS idx_learning_lessons_project
    ON learning_lessons(project_id, status, updated_at DESC);
