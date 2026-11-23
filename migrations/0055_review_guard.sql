-- Reviews are human ratings of accepted deliverables only. A candidate or a
-- draft is diagnostic output, not an artifact to rate. The handler and
-- internal/review both enforce this; the trigger closes any future write path
-- that reaches SQL directly.
--
-- The table is declared here as well as in 0030 because this migration is
-- applied in partial-migration tests that stop before 0030. IF NOT EXISTS keeps
-- the real install idempotent.
CREATE TABLE IF NOT EXISTS artifact_reviews (
    id              TEXT PRIMARY KEY,
    artifact_id     TEXT NOT NULL REFERENCES artifacts(id),
    job_id          TEXT NOT NULL,
    project_id      TEXT NOT NULL,
    reviewer        TEXT NOT NULL DEFAULT 'operator',
    score           REAL NOT NULL DEFAULT 0.0
                    CHECK (score >= 0.0 AND score <= 1.0),
    accepted        INTEGER NOT NULL DEFAULT 0,
    blinded         INTEGER NOT NULL DEFAULT 1,
    rubric_json     TEXT NOT NULL DEFAULT '{}',
    note            TEXT NOT NULL DEFAULT '',
    provenance_json TEXT NOT NULL DEFAULT '{}',
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX IF NOT EXISTS idx_artifact_reviews_artifact
    ON artifact_reviews(artifact_id, created_at);
CREATE INDEX IF NOT EXISTS idx_artifact_reviews_project
    ON artifact_reviews(project_id, created_at);

CREATE TRIGGER IF NOT EXISTS artifact_reviews_require_accepted
BEFORE INSERT ON artifact_reviews
WHEN (SELECT status FROM artifacts WHERE id = NEW.artifact_id) <> 'accepted'
BEGIN
	SELECT RAISE(ABORT, 'reviews require an accepted artifact');
END;
