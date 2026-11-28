-- Interactive inference spend (ADR-0091 addendum).
--
-- Grants cover jobs. The first-use flows (field assist, discovery, planning,
-- qualification) call a model outside a job, so their spend needs its own
-- record to count against the same horizon window and reduce background
-- availability. This is accounting, not admission: an operator-initiated call
-- is allowed to use the interactive ceiling, and Status clamps the remainder.
CREATE TABLE IF NOT EXISTS budget_interactive_spend (
    id           TEXT PRIMARY KEY,
    window_start TEXT NOT NULL REFERENCES budget_windows(window_start),
    kind         TEXT NOT NULL,
    project_id   TEXT,
    model        TEXT NOT NULL DEFAULT '',
    tokens       INTEGER NOT NULL DEFAULT 0 CHECK (tokens >= 0),
    wall_ns      INTEGER NOT NULL DEFAULT 0 CHECK (wall_ns >= 0),
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE INDEX IF NOT EXISTS idx_budget_interactive_window
    ON budget_interactive_spend(window_start);
