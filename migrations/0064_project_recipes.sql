-- Project → approved recipe pin (ADR-0157).
--
-- A pin is the only bridge from the recipe ledger to execution. It may only
-- name an approved recipe version whose manifest carries an SBOM and a digest;
-- the engine reads the pin when it starts a Job Pod.
CREATE TABLE IF NOT EXISTS project_recipes (
    project_id TEXT PRIMARY KEY,
    recipe_id  TEXT NOT NULL,
    version    TEXT NOT NULL,
    image      TEXT NOT NULL,
    digest     TEXT NOT NULL,
    pinned_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    FOREIGN KEY (recipe_id, version) REFERENCES recipe_versions(id, version)
);
