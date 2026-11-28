-- Durable step ledger (ADR-0153).
--
-- A step is one external side effect a job performs: an artifact write, a Git
-- commit, a tool call, or a HITL request. The unique (job_id, step_key) row is
-- the idempotency boundary: a resumed job can see that a step was already done
-- and reuse its result instead of repeating the side effect.
--
-- Steps intentionally do not cascade with jobs: the ledger is evidence and may
-- need to outlive a deleted/rebuilt job row, like the event log.
CREATE TABLE IF NOT EXISTS job_steps (
    id          TEXT PRIMARY KEY,
    job_id      TEXT NOT NULL,
    phase       TEXT NOT NULL,
    step_key    TEXT NOT NULL,
    action      TEXT NOT NULL,
    args_hash   TEXT NOT NULL DEFAULT '',
    state       TEXT NOT NULL DEFAULT 'running'
                CHECK (state IN ('pending','running','done','failed','uncertain')),
    result_json TEXT NOT NULL DEFAULT '{}',
    error       TEXT NOT NULL DEFAULT '',
    attempts    INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (job_id, step_key)
);

CREATE INDEX IF NOT EXISTS idx_job_steps_job
    ON job_steps(job_id, created_at);
CREATE INDEX IF NOT EXISTS idx_job_steps_state
    ON job_steps(state, updated_at);
