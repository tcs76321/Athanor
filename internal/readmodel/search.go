package readmodel

import (
	"context"
	"database/sql"
	"fmt"
)

// Search returns bounded entity matches for the global palette. The caller
// owns URL construction; this method only reads.
func (m *Model) Search(ctx context.Context, q string, limit int) ([]SearchHit, error) {
	db := m.db()
	if db == nil || q == "" {
		return nil, nil
	}
	var out []SearchHit

	projects, err := queryRows(ctx, db, `
		SELECT id, name, goal FROM projects
		  WHERE instr(lower(name), lower(?)) > 0 OR instr(lower(goal), lower(?)) > 0
		  ORDER BY updated_at DESC LIMIT ?`, func(rows *sql.Rows) (SearchHit, error) {
		var h SearchHit
		h.Kind = "Project"
		return h, rows.Scan(&h.ID, &h.Label, &h.Detail)
	}, q, q, limit)
	if err != nil {
		return nil, fmt.Errorf("searching projects: %w", err)
	}
	out = append(out, projects...)

	tasks, err := queryRows(ctx, db, `
		SELECT t.id, t.project_id, t.title, COALESCE(p.name, '')
		  FROM tasks t LEFT JOIN projects p ON p.id = t.project_id
		  WHERE instr(lower(t.title), lower(?)) > 0
		     OR instr(lower(t.description), lower(?)) > 0
		     OR instr(lower(p.name), lower(?)) > 0
		  ORDER BY t.updated_at DESC LIMIT ?`, func(rows *sql.Rows) (SearchHit, error) {
		var h SearchHit
		h.Kind = "Task"
		return h, rows.Scan(&h.ID, &h.ProjectID, &h.Label, &h.Detail)
	}, q, q, q, limit)
	if err != nil {
		return nil, fmt.Errorf("searching tasks: %w", err)
	}
	out = append(out, tasks...)

	artifacts, err := queryRows(ctx, db, `
		SELECT a.id, a.project_id, a.kind, a.status, COALESCE(p.name, '')
		  FROM artifacts a LEFT JOIN projects p ON p.id = a.project_id
		  WHERE instr(lower(a.kind), lower(?)) > 0
		     OR instr(lower(a.status), lower(?)) > 0
		     OR instr(lower(p.name), lower(?)) > 0
		     OR instr(lower(a.id), lower(?)) > 0
		  ORDER BY a.created_at DESC LIMIT ?`, func(rows *sql.Rows) (SearchHit, error) {
		var h SearchHit
		var kind, status string
		if err := rows.Scan(&h.ID, &h.ProjectID, &kind, &status, &h.Detail); err != nil {
			return h, err
		}
		h.Kind = "Artifact"
		h.Label = kind + " artifact"
		h.Detail = status + " · " + h.Detail
		return h, nil
	}, q, q, q, q, limit)
	if err != nil {
		return nil, fmt.Errorf("searching artifacts: %w", err)
	}
	out = append(out, artifacts...)

	jobs, err := queryRows(ctx, db, `
		SELECT j.id, COALESCE(j.project_id,''), j.state, COALESCE(t.title, ''), COALESCE(p.name, '')
		  FROM jobs j
		  LEFT JOIN tasks t ON t.id = j.task_id
		  LEFT JOIN projects p ON p.id = j.project_id
		  WHERE instr(lower(j.id), lower(?)) > 0
		     OR instr(lower(j.state), lower(?)) > 0
		     OR instr(lower(t.title), lower(?)) > 0
		     OR instr(lower(p.name), lower(?)) > 0
		  ORDER BY j.updated_at DESC LIMIT ?`, func(rows *sql.Rows) (SearchHit, error) {
		var h SearchHit
		var state, task, project string
		if err := rows.Scan(&h.ID, &h.ProjectID, &state, &task, &project); err != nil {
			return h, err
		}
		h.Kind = "Run"
		h.Label = state
		h.Detail = task
		if project != "" {
			if h.Detail != "" {
				h.Detail += " · " + project
			} else {
				h.Detail = project
			}
		}
		return h, nil
	}, q, q, q, q, limit)
	if err != nil {
		return nil, fmt.Errorf("searching runs: %w", err)
	}
	out = append(out, jobs...)
	return out, nil
}
