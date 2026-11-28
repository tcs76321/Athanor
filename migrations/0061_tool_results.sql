-- Pod tool-result evidence (ADR-0155).
--
-- Pods are deleted at terminal state. The product result is an artifact, but
-- the command evidence behind a pass/fail must survive the pod: exit code,
-- bounded stdout/stderr, duration, and truncation flags. One row per
-- (job, step_key), so a resumed candidate updates rather than duplicates.
CREATE TABLE IF NOT EXISTS tool_results (
    id               TEXT PRIMARY KEY,
    job_id           TEXT NOT NULL,
    project_id       TEXT,
    task_id          TEXT,
    phase            TEXT NOT NULL,
    tool             TEXT NOT NULL,
    step_key         TEXT NOT NULL,
    candidate_index  INTEGER NOT NULL DEFAULT 0,
    command          TEXT NOT NULL DEFAULT '',
    exit_code        INTEGER NOT NULL DEFAULT 0,
    stdout           TEXT NOT NULL DEFAULT '',
    stderr           TEXT NOT NULL DEFAULT '',
    stdout_truncated INTEGER NOT NULL DEFAULT 0 CHECK (stdout_truncated IN (0,1)),
    stderr_truncated INTEGER NOT NULL DEFAULT 0 CHECK (stderr_truncated IN (0,1)),
    duration_ms      INTEGER NOT NULL DEFAULT 0 CHECK (duration_ms >= 0),
    created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (job_id, step_key)
);

CREATE INDEX IF NOT EXISTS idx_tool_results_job
    ON tool_results(job_id, created_at);
CREATE INDEX IF NOT EXISTS idx_tool_results_tool
    ON tool_results(tool, created_at);
