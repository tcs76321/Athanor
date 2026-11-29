-- Capability recipe ledger (ADR-0157).
--
-- A recipe version is proposed with its manifest, evidence, and cited model
-- review. Build consent and use consent are separate rows in recipe_consents;
-- a version cannot be used until both the engine (ValidateApproved) and the
-- user (ApproveUse) have passed. No update is automatic.
CREATE TABLE IF NOT EXISTS recipe_versions (
    id            TEXT NOT NULL,
    version       TEXT NOT NULL,
    technology    TEXT NOT NULL,
    status        TEXT NOT NULL CHECK (status IN
                    ('proposed','build_approved','built','approved','rejected','revoked')),
    manifest_json TEXT NOT NULL,
    evidence_json TEXT NOT NULL DEFAULT '{}',
    review_json   TEXT NOT NULL DEFAULT '{}',
    evidence_hash TEXT NOT NULL,
    review_hash   TEXT NOT NULL,
    sbom          TEXT NOT NULL DEFAULT '',
    digest        TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    PRIMARY KEY (id, version)
);

CREATE INDEX IF NOT EXISTS idx_recipe_versions_status
    ON recipe_versions(status, updated_at DESC);

CREATE TABLE IF NOT EXISTS recipe_consents (
    id            TEXT PRIMARY KEY,
    recipe_id     TEXT NOT NULL,
    version       TEXT NOT NULL,
    stage         TEXT NOT NULL CHECK (stage IN ('build','use')),
    decision      TEXT NOT NULL CHECK (decision IN ('approved','rejected')),
    scope         TEXT NOT NULL CHECK (scope IN ('global','project')),
    project_id    TEXT,
    evidence_hash TEXT NOT NULL DEFAULT '',
    review_hash   TEXT NOT NULL DEFAULT '',
    note          TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    CHECK ((scope = 'project' AND project_id IS NOT NULL) OR
           (scope = 'global' AND project_id IS NULL)),
    FOREIGN KEY (recipe_id, version) REFERENCES recipe_versions(id, version)
);

CREATE INDEX IF NOT EXISTS idx_recipe_consents_recipe
    ON recipe_consents(recipe_id, version, created_at ASC);

CREATE TABLE IF NOT EXISTS recipe_events (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id  TEXT NOT NULL,
    version    TEXT NOT NULL,
    event      TEXT NOT NULL,
    data_json  TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE INDEX IF NOT EXISTS idx_recipe_events_recipe
    ON recipe_events(recipe_id, version, id ASC);
