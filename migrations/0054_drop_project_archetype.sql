-- 0054_drop_project_archetype: a project has capabilities, not an archetype.
--
-- Migration 0033 added capabilities_json and backfilled it from the legacy
-- archetype column. The column is now dead: projects are inferred from their
-- goal and repository, and a task carries its own capability. SQLite refuses
-- to drop a column referenced by a CHECK constraint, so rebuild the table and
-- recreate its indexes and updated_at trigger.

CREATE TABLE projects_new (
	id                 TEXT PRIMARY KEY,
	name               TEXT NOT NULL UNIQUE,
	goal               TEXT NOT NULL,
	status             TEXT NOT NULL DEFAULT 'active'
	                   CHECK (status IN ('active','paused','archived')),
	preferences_json   TEXT NOT NULL DEFAULT '{}',
	created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
	updated_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
	repository_path    TEXT,
	execution_json     TEXT NOT NULL DEFAULT '{}',
	capabilities_json  TEXT NOT NULL DEFAULT '[]',
	priority           TEXT NOT NULL DEFAULT 'medium'
	                   CHECK (priority IN ('critical', 'high', 'medium', 'low')),
	boundaries         TEXT NOT NULL DEFAULT '',
	sources_json       TEXT NOT NULL DEFAULT '[]',
	onramp             TEXT NOT NULL DEFAULT ''
	                   CHECK (onramp IN ('', 'direct', 'explore')),
	approved_plan_id   TEXT NOT NULL DEFAULT ''
);

INSERT INTO projects_new (
	id, name, goal, status, preferences_json, created_at, updated_at,
	repository_path, execution_json, capabilities_json, priority,
	boundaries, sources_json, onramp, approved_plan_id
)
SELECT
	id, name, goal, status, preferences_json, created_at, updated_at,
	repository_path, execution_json, capabilities_json, priority,
	boundaries, sources_json, onramp, approved_plan_id
FROM projects;

DROP TABLE projects;
ALTER TABLE projects_new RENAME TO projects;

CREATE UNIQUE INDEX projects_one_critical ON projects(priority) WHERE priority = 'critical';
CREATE INDEX projects_priority ON projects(priority, created_at);

CREATE TRIGGER projects_touch_updated_at AFTER UPDATE ON projects
BEGIN
	UPDATE projects SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = NEW.id;
END;
