-- Experiment ledger (ADR-0150).
--
-- A run is one arm's measured outcome. It is deliberately separate from
-- strategy_outcomes: an experiment can be a counterfactual shadow arm that
-- never accepts an artifact, and a later comparison groups runs by arm.
--
-- project/task/job ids are intentionally not foreign keys: the ledger must
-- outlive the entities it references, like the event log.
CREATE TABLE IF NOT EXISTS experiment_runs (
    id             TEXT PRIMARY KEY,
    kind           TEXT NOT NULL CHECK (kind IN ('shadow','ab','probe')),
    project_id     TEXT,
    task_id        TEXT,
    subject_job_id TEXT,
    shadow_job_id  TEXT,
    arm            TEXT NOT NULL,
    model          TEXT NOT NULL DEFAULT '',
    tokens         INTEGER NOT NULL DEFAULT 0 CHECK (tokens >= 0),
    wall_ms        INTEGER NOT NULL DEFAULT 0 CHECK (wall_ms >= 0),
    score          REAL NOT NULL DEFAULT 0,
    accepted       INTEGER NOT NULL DEFAULT 0 CHECK (accepted IN (0,1)),
    result         TEXT NOT NULL DEFAULT '',
    details_json   TEXT NOT NULL DEFAULT '{}',
    created_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE INDEX IF NOT EXISTS idx_experiment_runs_created
    ON experiment_runs(created_at);
CREATE INDEX IF NOT EXISTS idx_experiment_runs_subject
    ON experiment_runs(subject_job_id);
CREATE INDEX IF NOT EXISTS idx_experiment_runs_arm
    ON experiment_runs(arm, created_at);
