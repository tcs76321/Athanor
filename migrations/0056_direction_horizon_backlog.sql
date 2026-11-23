-- Direction horizons, multi-selection, and the project backlog.
--
-- A direction portfolio is still one discovery session, but an operator may
-- compose a small set of initial directions and queue the rest as later work.
-- Existing rows are treated as initial so old sessions keep working.
ALTER TABLE discovery_options ADD COLUMN horizon TEXT NOT NULL DEFAULT 'initial';
ALTER TABLE discovery_options ADD COLUMN first_slice TEXT NOT NULL DEFAULT '';

ALTER TABLE discovery_sessions ADD COLUMN selected_option_ids_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE discovery_sessions ADD COLUMN selection_mode TEXT NOT NULL DEFAULT 'single';
ALTER TABLE plan_sessions ADD COLUMN option_ids_json TEXT NOT NULL DEFAULT '[]';

CREATE TABLE IF NOT EXISTS project_backlog_items (
	id             TEXT PRIMARY KEY,
	project_id     TEXT NOT NULL REFERENCES projects(id),
	source_option_id TEXT NOT NULL DEFAULT '',
	title          TEXT NOT NULL,
	outcome        TEXT NOT NULL DEFAULT '',
	method         TEXT NOT NULL DEFAULT '',
	check_text     TEXT NOT NULL DEFAULT '',
	scope          TEXT NOT NULL DEFAULT '',
	first_slice    TEXT NOT NULL DEFAULT '',
	horizon        TEXT NOT NULL DEFAULT 'later',
	status         TEXT NOT NULL DEFAULT 'queued'
	               CHECK (status IN ('queued','planned','dismissed')),
	created_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
	updated_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX IF NOT EXISTS idx_project_backlog_project
	ON project_backlog_items(project_id, created_at);
