-- One durable experience record per terminal job (the learning substrate).
--
-- The record is a snapshot of what the job was, what it did, and how it
-- ended. It is derived from persisted state (job, task, project, evaluation,
-- strategy outcome, events), so a later learning pass can attribute outcomes
-- without replaying the run.
CREATE TABLE IF NOT EXISTS task_experiences (
    id                 TEXT PRIMARY KEY,
    job_id             TEXT NOT NULL UNIQUE,
    project_id         TEXT NOT NULL,
    task_id            TEXT NOT NULL,
    capability         TEXT NOT NULL DEFAULT '',
    language           TEXT NOT NULL DEFAULT '',
    outcome            TEXT NOT NULL,
    accepted           INTEGER NOT NULL DEFAULT 0,
    tests_ran          INTEGER NOT NULL DEFAULT 0,
    tests_passed       INTEGER NOT NULL DEFAULT 0,
    candidates         INTEGER NOT NULL DEFAULT 0,
    repairs            INTEGER NOT NULL DEFAULT 0,
    reflection_loops   INTEGER NOT NULL DEFAULT 0,
    tokens             INTEGER NOT NULL DEFAULT 0,
    wall_ms            INTEGER NOT NULL DEFAULT 0,
    model_roles_json   TEXT NOT NULL DEFAULT '[]',
    operations_json    TEXT NOT NULL DEFAULT '[]',
    failure_class      TEXT NOT NULL DEFAULT '',
    created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE INDEX IF NOT EXISTS idx_task_experiences_project
    ON task_experiences(project_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_task_experiences_capability
    ON task_experiences(capability, language, outcome);
