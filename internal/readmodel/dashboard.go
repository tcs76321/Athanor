package readmodel

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

func (m *Model) count(ctx context.Context, query string, args ...any) (int, error) {
	db := m.db()
	if db == nil {
		return 0, nil
	}
	var n int
	if err := db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("counting: %w", err)
	}
	return n, nil
}

// ActiveAlarmCount is the number of unresolved alarms.
func (m *Model) ActiveAlarmCount(ctx context.Context) (int, error) {
	return m.count(ctx, `SELECT COUNT(*) FROM alarms WHERE status = 'active'`)
}

// RecentFailureCount is the number of jobs that failed in the last 24 hours.
func (m *Model) RecentFailureCount(ctx context.Context) (int, error) {
	return m.count(ctx, `SELECT COUNT(*) FROM jobs
		  WHERE state = 'failed'
		    AND updated_at >= strftime('%Y-%m-%dT%H:%M:%fZ','now','-24 hours')`)
}

// ActiveJobCount reports whether any job can currently be using inference.
// Paused and awaiting jobs are excluded: they hold no residency.
func (m *Model) ActiveJobCount(ctx context.Context) (int, error) {
	return m.count(ctx, `SELECT COUNT(*) FROM jobs WHERE state IN
		 ('queued','context_building','planning','diverging','evaluating',
		  'reflecting','synthesizing','comparing')`)
}

// LatestJob returns the newest job for a project.
func (m *Model) LatestJob(ctx context.Context, projectID string) (LatestJob, error) {
	db := m.db()
	if db == nil {
		return LatestJob{}, nil
	}
	var j LatestJob
	err := db.QueryRowContext(ctx,
		`SELECT id, state FROM jobs WHERE project_id = ? ORDER BY created_at DESC LIMIT 1`,
		projectID).Scan(&j.ID, &j.State)
	if errors.Is(err, sql.ErrNoRows) {
		return LatestJob{}, nil
	}
	if err != nil {
		return LatestJob{}, fmt.Errorf("loading latest job: %w", err)
	}
	j.Found = true
	return j, nil
}

// ProjectCount is the number of projects. It keeps the first-run redirect
// working when a partial UI dependency set omits the project repository.
func (m *Model) ProjectCount(ctx context.Context) (int, error) {
	return m.count(ctx, `SELECT COUNT(*) FROM projects`)
}

// ArtifactCount is the number of artifacts for a project.
func (m *Model) ArtifactCount(ctx context.Context, projectID string) (int, error) {
	return m.count(ctx, `SELECT COUNT(*) FROM artifacts WHERE project_id = ?`, projectID)
}

// TaskCount is the number of tasks for a project.
func (m *Model) TaskCount(ctx context.Context, projectID string) (int, error) {
	return m.count(ctx, `SELECT COUNT(*) FROM tasks WHERE project_id = ?`, projectID)
}
