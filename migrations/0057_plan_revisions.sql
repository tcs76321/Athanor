-- Plan Studio: immutable plan revisions and the bounded editor conversation.
ALTER TABLE plan_sessions ADD COLUMN selected_revision_id TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS plan_revisions (
	id                 TEXT PRIMARY KEY,
	session_id         TEXT NOT NULL REFERENCES plan_sessions(id) ON DELETE CASCADE,
	candidate_id       TEXT NOT NULL REFERENCES plan_candidates(id) ON DELETE CASCADE,
	parent_revision_id TEXT NOT NULL DEFAULT '',
	author             TEXT NOT NULL DEFAULT 'user',
	instruction        TEXT NOT NULL DEFAULT '',
	model              TEXT NOT NULL DEFAULT '',
	title              TEXT NOT NULL,
	summary            TEXT NOT NULL DEFAULT '',
	tasks_json         TEXT NOT NULL DEFAULT '[]',
	risks_json         TEXT NOT NULL DEFAULT '[]',
	assumptions_json   TEXT NOT NULL DEFAULT '[]',
	created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX IF NOT EXISTS idx_plan_revisions_candidate
	ON plan_revisions(candidate_id, created_at);

CREATE TABLE IF NOT EXISTS plan_edit_messages (
	id                  TEXT PRIMARY KEY,
	session_id          TEXT NOT NULL REFERENCES plan_sessions(id) ON DELETE CASCADE,
	candidate_id        TEXT NOT NULL REFERENCES plan_candidates(id) ON DELETE CASCADE,
	role                TEXT NOT NULL,
	content             TEXT NOT NULL DEFAULT '',
	proposed_revision_id TEXT NOT NULL DEFAULT '',
	created_at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX IF NOT EXISTS idx_plan_edit_messages_candidate
	ON plan_edit_messages(candidate_id, created_at);

-- Existing candidates become the first revision so the editor has a base.
INSERT INTO plan_revisions
	(id, session_id, candidate_id, author, title, summary, tasks_json, risks_json, assumptions_json)
SELECT
	lower(hex(randomblob(16))), session_id, id, 'system', title, summary, tasks_json, risks_json, assumptions_json
FROM plan_candidates
WHERE NOT EXISTS (
	SELECT 1 FROM plan_revisions pr WHERE pr.candidate_id = plan_candidates.id
);
