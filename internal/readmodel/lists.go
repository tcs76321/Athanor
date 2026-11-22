package readmodel

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ListAlarms returns alarms newest first. activeOnly filters resolved rows.
func (m *Model) ListAlarms(ctx context.Context, limit int, activeOnly bool) ([]Alarm, error) {
	db := m.db()
	if db == nil {
		return nil, nil
	}
	query := `SELECT id, category, level, message, status, created_at FROM alarms`
	if activeOnly {
		query += ` WHERE status = 'active'`
	}
	query += ` ORDER BY created_at DESC LIMIT ?`
	return queryRows(ctx, db, query, func(rows *sql.Rows) (Alarm, error) {
		var a Alarm
		return a, rows.Scan(&a.ID, &a.Category, &a.Level, &a.Message, &a.Status, &a.CreatedAt)
	}, limit)
}

// ListFailedJobs returns jobs that failed in the last 24 hours.
func (m *Model) ListFailedJobs(ctx context.Context, limit int) ([]FailedJob, error) {
	db := m.db()
	if db == nil {
		return nil, nil
	}
	return queryRows(ctx, db, `
		SELECT id, COALESCE(project_id,''), updated_at
		  FROM jobs WHERE state = 'failed'
		    AND updated_at >= strftime('%Y-%m-%dT%H:%M:%fZ','now','-24 hours')
		 ORDER BY updated_at DESC LIMIT ?`, func(rows *sql.Rows) (FailedJob, error) {
		var f FailedJob
		return f, rows.Scan(&f.ID, &f.ProjectID, &f.UpdatedAt)
	}, limit)
}

// ListRuns returns the global run history, newest first, filtered by state
// and project. Empty filters match everything.
func (m *Model) ListRuns(ctx context.Context, state, projectID string, limit int) ([]Run, error) {
	db := m.db()
	if db == nil {
		return nil, nil
	}
	return queryRows(ctx, db, `
		SELECT j.id, COALESCE(j.project_id,''), COALESCE(p.name,''),
		       COALESCE(j.task_id,''), COALESCE(t.title,''), j.state, j.attempt,
		       COALESCE(j.started_at,''), COALESCE(j.finished_at,''), j.created_at
		  FROM jobs j
		  LEFT JOIN projects p ON p.id = j.project_id
		  LEFT JOIN tasks t ON t.id = j.task_id
		 WHERE (? = '' OR j.state = ?)
		   AND (? = '' OR j.project_id = ?)
		 ORDER BY j.created_at DESC, j.id DESC
		 LIMIT ?`, func(rows *sql.Rows) (Run, error) {
		var r Run
		return r, rows.Scan(&r.ID, &r.ProjectID, &r.ProjectName, &r.TaskID, &r.TaskTitle,
			&r.State, &r.Attempt, &r.Started, &r.Finished, &r.Created)
	}, state, state, projectID, projectID, limit)
}

// ListActions returns one job's persisted tool actions in sequence order.
func (m *Model) ListActions(ctx context.Context, jobID string) ([]Action, error) {
	db := m.db()
	if db == nil {
		return nil, nil
	}
	return queryRows(ctx, db, `
		SELECT seq, tool, status, request_json, COALESCE(response_json,''), created_at
		  FROM actions WHERE job_id = ? ORDER BY seq`, func(rows *sql.Rows) (Action, error) {
		var a Action
		return a, rows.Scan(&a.Seq, &a.Tool, &a.Status, &a.RequestJSON, &a.ResponseJSON, &a.CreatedAt)
	}, jobID)
}

// ListDecisions returns recent HITL decisions.
func (m *Model) ListDecisions(ctx context.Context, limit int) ([]Decision, error) {
	db := m.db()
	if db == nil {
		return nil, nil
	}
	return queryRows(ctx, db, `
		SELECT id, type, severity, status, COALESCE(job_id,''), created_at, payload_json
		  FROM hitl_requests ORDER BY created_at DESC LIMIT ?`, func(rows *sql.Rows) (Decision, error) {
		var d Decision
		return d, rows.Scan(&d.ID, &d.Type, &d.Severity, &d.Status, &d.JobID, &d.CreatedAt, &d.Payload)
	}, limit)
}

// ListQuarantine returns recent quarantined files.
func (m *Model) ListQuarantine(ctx context.Context, limit int) ([]Quarantine, error) {
	db := m.db()
	if db == nil {
		return nil, nil
	}
	return queryRows(ctx, db, `
		SELECT relpath, reason, source_size, pipeline, ingested_at
		  FROM quarantined_files ORDER BY ingested_at DESC LIMIT ?`, func(rows *sql.Rows) (Quarantine, error) {
		var q Quarantine
		return q, rows.Scan(&q.Relpath, &q.Reason, &q.Size, &q.Pipeline, &q.IngestedAt)
	}, limit)
}

// ListState returns system_state rows, bounded by limit.
func (m *Model) ListState(ctx context.Context, limit int) ([]State, error) {
	db := m.db()
	if db == nil {
		return nil, nil
	}
	return queryRows(ctx, db, `SELECT key, value FROM system_state ORDER BY key LIMIT ?`,
		func(rows *sql.Rows) (State, error) {
			var s State
			return s, rows.Scan(&s.Key, &s.Value)
		}, limit)
}

// ListDaydream returns recent daydream logs.
func (m *Model) ListDaydream(ctx context.Context, limit int) ([]Daydream, error) {
	db := m.db()
	if db == nil {
		return nil, nil
	}
	return queryRows(ctx, db, `
		SELECT id, action, persona_used, started_at, finished_at,
		       chunks_processed, tokens_saved, dormant_index_entries_added,
		       artifacts_json, corrections_json, insights_json
		  FROM daydream_logs ORDER BY started_at DESC LIMIT ?`, func(rows *sql.Rows) (Daydream, error) {
		var d Daydream
		return d, rows.Scan(&d.ID, &d.Action, &d.Persona, &d.StartedAt, &d.FinishedAt,
			&d.Chunks, &d.TokensSaved, &d.Dormant, &d.ArtifactsJSON,
			&d.CorrectionsJSON, &d.InsightsJSON)
	}, limit)
}

// ListCompacted returns recent compacted memory, without content bodies.
func (m *Model) ListCompacted(ctx context.Context, limit int) ([]Compacted, error) {
	db := m.db()
	if db == nil {
		return nil, nil
	}
	return queryRows(ctx, db, `
		SELECT id, kind, profile_type, persona, COALESCE(project_id,''), COALESCE(job_id,''),
		       source_bytes, compacted_bytes, created_at
		  FROM compacted_memory ORDER BY created_at DESC LIMIT ?`, func(rows *sql.Rows) (Compacted, error) {
		var c Compacted
		return c, rows.Scan(&c.ID, &c.Kind, &c.ProfileType, &c.Persona, &c.ProjectID,
			&c.JobID, &c.SourceBytes, &c.CompactedBytes, &c.CreatedAt)
	}, limit)
}

// GetCompacted loads one compacted-memory row including its content.
func (m *Model) GetCompacted(ctx context.Context, id string) (Compacted, error) {
	db := m.db()
	if db == nil {
		return Compacted{}, ErrNotFound
	}
	var c Compacted
	err := db.QueryRowContext(ctx, `
		SELECT id, kind, profile_type, persona, COALESCE(project_id,''), COALESCE(job_id,''),
		       source_bytes, compacted_bytes, created_at, content
		  FROM compacted_memory WHERE id = ?`, id).
		Scan(&c.ID, &c.Kind, &c.ProfileType, &c.Persona, &c.ProjectID, &c.JobID,
			&c.SourceBytes, &c.CompactedBytes, &c.CreatedAt, &c.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return Compacted{}, ErrNotFound
	}
	if err != nil {
		return Compacted{}, fmt.Errorf("loading compacted memory: %w", err)
	}
	return c, nil
}

// ListChunks returns recent context chunks, without content bodies.
func (m *Model) ListChunks(ctx context.Context, limit int) ([]Chunk, error) {
	db := m.db()
	if db == nil {
		return nil, nil
	}
	return queryRows(ctx, db, `
		SELECT id, source_relpath, kind, COALESCE(project_id,''), line_start, line_end,
		       length(content), created_at
		  FROM context_chunks ORDER BY created_at DESC LIMIT ?`, func(rows *sql.Rows) (Chunk, error) {
		var c Chunk
		return c, rows.Scan(&c.ID, &c.SourceRelpath, &c.Kind, &c.ProjectID,
			&c.LineStart, &c.LineEnd, &c.Bytes, &c.CreatedAt)
	}, limit)
}

// GetChunk loads one context chunk including its bytes.
func (m *Model) GetChunk(ctx context.Context, id string) (Chunk, error) {
	db := m.db()
	if db == nil {
		return Chunk{}, ErrNotFound
	}
	var c Chunk
	err := db.QueryRowContext(ctx, `
		SELECT id, source_relpath, kind, COALESCE(project_id,''), line_start, line_end,
		       length(content), created_at, content
		  FROM context_chunks WHERE id = ?`, id).
		Scan(&c.ID, &c.SourceRelpath, &c.Kind, &c.ProjectID, &c.LineStart,
			&c.LineEnd, &c.Bytes, &c.CreatedAt, &c.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return Chunk{}, ErrNotFound
	}
	if err != nil {
		return Chunk{}, fmt.Errorf("loading context chunk: %w", err)
	}
	return c, nil
}

// ListDormant returns recent dormant-index rows.
func (m *Model) ListDormant(ctx context.Context, limit int) ([]Dormant, error) {
	db := m.db()
	if db == nil {
		return nil, nil
	}
	return queryRows(ctx, db, `
		SELECT chunk_id, summary, summary_status, created_at
		  FROM dormant_index ORDER BY created_at DESC LIMIT ?`, func(rows *sql.Rows) (Dormant, error) {
		var d Dormant
		return d, rows.Scan(&d.ChunkID, &d.Summary, &d.Status, &d.CreatedAt)
	}, limit)
}

// ListEmbeddings returns recent memory-embedding rows.
func (m *Model) ListEmbeddings(ctx context.Context, limit int) ([]Embedding, error) {
	db := m.db()
	if db == nil {
		return nil, nil
	}
	return queryRows(ctx, db, `
		SELECT owner_id, source_kind, model, dim, COALESCE(project_id,''), COALESCE(job_id,''), created_at
		  FROM memory_embeddings ORDER BY created_at DESC LIMIT ?`, func(rows *sql.Rows) (Embedding, error) {
		var e Embedding
		return e, rows.Scan(&e.OwnerID, &e.SourceKind, &e.Model, &e.Dim, &e.ProjectID, &e.JobID, &e.CreatedAt)
	}, limit)
}

// ListSources returns recent indexed-source rows.
func (m *Model) ListSources(ctx context.Context, limit int) ([]Source, error) {
	db := m.db()
	if db == nil {
		return nil, nil
	}
	return queryRows(ctx, db, `
		SELECT project_id, relpath, lang, size, chunks, status, indexed_at
		  FROM indexed_sources ORDER BY indexed_at DESC LIMIT ?`, func(rows *sql.Rows) (Source, error) {
		var s Source
		return s, rows.Scan(&s.ProjectID, &s.Relpath, &s.Lang, &s.Size, &s.Chunks, &s.Status, &s.IndexedAt)
	}, limit)
}

// ListActive returns recent active-chunk pointers.
func (m *Model) ListActive(ctx context.Context, limit int) ([]Active, error) {
	db := m.db()
	if db == nil {
		return nil, nil
	}
	return queryRows(ctx, db, `
		SELECT scope_id, chunk_id, updated_at
		  FROM context_active ORDER BY updated_at DESC LIMIT ?`, func(rows *sql.Rows) (Active, error) {
		var a Active
		return a, rows.Scan(&a.ScopeID, &a.ChunkID, &a.UpdatedAt)
	}, limit)
}

// MemoryCounts returns the four memory-inspector totals in one query.
func (m *Model) MemoryCounts(ctx context.Context) (MemoryCounts, error) {
	db := m.db()
	if db == nil {
		return MemoryCounts{}, nil
	}
	var c MemoryCounts
	err := db.QueryRowContext(ctx, `
		SELECT (SELECT COUNT(*) FROM compacted_memory),
		       (SELECT COUNT(*) FROM context_chunks),
		       (SELECT COUNT(*) FROM dormant_index),
		       (SELECT COUNT(*) FROM memory_embeddings)`).
		Scan(&c.Compacted, &c.Chunks, &c.Dormant, &c.Embeddings)
	if err != nil {
		return MemoryCounts{}, fmt.Errorf("counting memory: %w", err)
	}
	return c, nil
}

// RuntimeCounts returns the runtime-inspector totals in one query.
func (m *Model) RuntimeCounts(ctx context.Context) (RuntimeCounts, error) {
	db := m.db()
	if db == nil {
		return RuntimeCounts{}, nil
	}
	var c RuntimeCounts
	err := db.QueryRowContext(ctx, `
		SELECT (SELECT COUNT(*) FROM jobs), (SELECT COUNT(*) FROM events),
		       (SELECT COUNT(*) FROM artifacts), (SELECT COUNT(*) FROM corrections),
		       (SELECT COUNT(*) FROM strategy_outcomes),
		       (SELECT COUNT(*) FROM system_state), (SELECT COUNT(*) FROM quarantined_files)`).
		Scan(&c.Jobs, &c.Events, &c.Artifacts, &c.Corrections,
			&c.Outcomes, &c.State, &c.Quarantined)
	if err != nil {
		return RuntimeCounts{}, fmt.Errorf("counting runtime: %w", err)
	}
	return c, nil
}
