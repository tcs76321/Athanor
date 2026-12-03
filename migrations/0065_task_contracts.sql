-- Task contracts (the capability manifest for one piece of work).
--
-- A contract is the complete, approved statement of what a task may do:
-- workspace, deliverables, environment, network hosts, packages, commands,
-- external actions, budget, and acceptance checks. Approvals bind to the
-- canonical content hash; changing the contract invalidates the affected
-- approvals.
CREATE TABLE IF NOT EXISTS task_contracts (
    id          TEXT PRIMARY KEY,
    project_id  TEXT NOT NULL DEFAULT '',
    task_id     TEXT NOT NULL DEFAULT '',
    version     INTEGER NOT NULL DEFAULT 1,
    hash        TEXT NOT NULL,
    body_json   TEXT NOT NULL,
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE INDEX IF NOT EXISTS idx_task_contracts_project
    ON task_contracts(project_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_task_contracts_task
    ON task_contracts(task_id, created_at DESC);

-- Append-only contract audit trail (created, approved, rejected, superseded).
CREATE TABLE IF NOT EXISTS task_contract_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    contract_id TEXT NOT NULL,
    event       TEXT NOT NULL,
    data_json   TEXT NOT NULL DEFAULT '{}',
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE INDEX IF NOT EXISTS idx_task_contract_events_contract
    ON task_contract_events(contract_id, id ASC);
