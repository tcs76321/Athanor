// Package experience captures one durable, structured record per terminal job.
//
// It is the learning substrate: every job leaves a snapshot of what it was,
// what it did, and how it ended. The record is derived from persisted state
// (job, task, project, evaluation, strategy outcome, events), so a later
// learning pass can attribute outcomes without replaying the run.
package experience

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/tcs76321/athanor/internal/cognitive"
	"github.com/tcs76321/athanor/internal/evaluation"
	"github.com/tcs76321/athanor/internal/ids"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/internal/strategy"
)

// ErrNotFound reports a missing experience.
var ErrNotFound = errors.New("experience: not found")

// Experience is one job's learning record.
type Experience struct {
	ID              string
	JobID           string
	ProjectID       string
	TaskID          string
	Capability      string
	Language        string
	Outcome         string
	Accepted        bool
	TestsRan        bool
	TestsPassed     bool
	Candidates      int
	Repairs         int
	ReflectionLoops int
	Tokens          int
	WallMS          int64
	ModelRoles      []string
	Operations      []cognitive.Operation
	FailureClass    string
	CreatedAt       time.Time
}

// Repo captures and reads experiences.
type Repo struct {
	db       *store.Store
	jobs     *job.Repository
	projects *project.Repo
	evals    *evaluation.Repo
	strategy *strategy.Repo
}

// NewRepo returns an experience repository over s.
func NewRepo(s *store.Store) *Repo {
	return &Repo{
		db:       s,
		jobs:     job.NewRepository(s),
		projects: project.NewRepo(s),
		evals:    evaluation.NewRepo(s),
		strategy: strategy.NewRepo(s),
	}
}

// Record snapshots one job. It is idempotent: a second call returns the first
// record. A missing strategy outcome is tolerated (capture is best-effort),
// and the job state supplies the fallback outcome.
func (r *Repo) Record(ctx context.Context, jobID string) (Experience, error) {
	if r == nil || r.db == nil {
		return Experience{}, errors.New("experience: nil store")
	}
	if existing, ok, err := r.byJob(ctx, jobID); err != nil || ok {
		return existing, err
	}
	j, err := r.jobs.Get(ctx, jobID)
	if err != nil {
		return Experience{}, fmt.Errorf("experience: loading job: %w", err)
	}
	t, err := r.projects.Task(ctx, j.TaskID)
	if err != nil {
		return Experience{}, fmt.Errorf("experience: loading task: %w", err)
	}
	p, err := r.projects.Get(ctx, j.ProjectID)
	if err != nil {
		return Experience{}, fmt.Errorf("experience: loading project: %w", err)
	}
	capability := project.CapabilityFor(p, t)
	language := project.DetectLanguage(p.RepositoryPath, p.TestCommand())

	exp := Experience{
		ID:         ids.New(),
		JobID:      jobID,
		ProjectID:  j.ProjectID,
		TaskID:     j.TaskID,
		Capability: capability,
		Language:   language,
		Outcome:    string(j.State),
		CreatedAt:  time.Now().UTC(),
	}
	if j.State == job.StateCompleted {
		exp.Accepted = true
	}
	if j.StartedAt != nil && j.FinishedAt != nil {
		exp.WallMS = j.FinishedAt.Sub(*j.StartedAt).Milliseconds()
		if exp.WallMS < 0 {
			exp.WallMS = 0
		}
	}

	if out, oerr := r.strategy.GetOutcomeByJob(ctx, jobID); oerr == nil {
		exp.Outcome = out.Result
		exp.Accepted = out.Result == strategy.ResultAcceptedNew || out.Result == strategy.ResultAcceptedPrevious
		exp.Candidates = out.Candidates
		exp.Repairs = out.Refines
		exp.ReflectionLoops = out.ReflectionLoops
		exp.Tokens = out.TokenCost
		if out.WallTime > 0 {
			exp.WallMS = out.WallTime.Milliseconds()
		}
		exp.Operations = out.Operations
	}
	if prof, perr := r.strategy.GetProfileByJob(ctx, jobID); perr == nil {
		seen := map[string]bool{}
		for _, sig := range prof.Signature {
			role := sig.Persona
			if role != "" && !seen[role] {
				seen[role] = true
				exp.ModelRoles = append(exp.ModelRoles, role)
			}
		}
	}

	if recs, eerr := r.evals.ListByJob(ctx, jobID); eerr == nil {
		for _, rec := range recs {
			if rec.PassedTests {
				exp.TestsPassed = true
			}
		}
	}
	events, _ := r.db.QueryEvents(ctx, store.EventFilter{JobID: jobID, Category: "jobs"})
	for _, ev := range events {
		var d struct {
			Event    string `json:"event"`
			Substate string `json:"substate"`
		}
		if json.Unmarshal([]byte(ev.DataJSON), &d) != nil {
			continue
		}
		if d.Event == "substate_entered" && d.Substate == "running_tests" {
			exp.TestsRan = true
		}
		if d.Event == "self_refine" {
			exp.Repairs++
		}
		if d.Event == "job_failed" || d.Event == "phase_failed" {
			exp.FailureClass = d.Event
		}
	}
	if exp.FailureClass == "" && j.State == job.StateFailed {
		exp.FailureClass = "failed"
	}

	if err := r.insert(ctx, exp); err != nil {
		return Experience{}, err
	}
	got, ok, err := r.byJob(ctx, jobID)
	if err != nil || !ok {
		return Experience{}, fmt.Errorf("experience: reading back %s: %w", jobID, err)
	}
	return got, nil
}

func (r *Repo) insert(ctx context.Context, e Experience) error {
	roles, err := json.Marshal(nonNilStrings(e.ModelRoles))
	if err != nil {
		return fmt.Errorf("experience: marshal roles: %w", err)
	}
	ops, err := json.Marshal(nonNilOperations(e.Operations))
	if err != nil {
		return fmt.Errorf("experience: marshal operations: %w", err)
	}
	_, err = r.db.DB().ExecContext(ctx, `
		INSERT INTO task_experiences
		  (id, job_id, project_id, task_id, capability, language, outcome, accepted,
		   tests_ran, tests_passed, candidates, repairs, reflection_loops, tokens,
		   wall_ms, model_roles_json, operations_json, failure_class, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(job_id) DO NOTHING`,
		e.ID, e.JobID, e.ProjectID, e.TaskID, e.Capability, e.Language, e.Outcome,
		boolInt(e.Accepted), boolInt(e.TestsRan), boolInt(e.TestsPassed),
		e.Candidates, e.Repairs, e.ReflectionLoops, e.Tokens, e.WallMS,
		string(roles), string(ops), e.FailureClass, e.CreatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("experience: insert: %w", err)
	}
	return nil
}

// RecordExperience captures one job and discards the returned record. It is
// the engine seam; a capture failure is logged by the caller and never fails
// the job.
func (r *Repo) RecordExperience(ctx context.Context, jobID string) error {
	_, err := r.Record(ctx, jobID)
	return err
}

// Get loads one experience by job.
func (r *Repo) Get(ctx context.Context, jobID string) (Experience, error) {
	e, ok, err := r.byJob(ctx, jobID)
	if err != nil {
		return Experience{}, err
	}
	if !ok {
		return Experience{}, ErrNotFound
	}
	return e, nil
}

// List returns experiences for a project, newest first. An empty project lists
// all. limit is capped at 500.
func (r *Repo) List(ctx context.Context, projectID string, limit int) ([]Experience, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("experience: nil store")
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	query := `SELECT ` + columns + ` FROM task_experiences`
	args := []any{}
	if projectID != "" {
		query += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	query += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.db.ReadDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("experience: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Experience
	for rows.Next() {
		e, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("experience: rows: %w", err)
	}
	return out, nil
}

func (r *Repo) byJob(ctx context.Context, jobID string) (Experience, bool, error) {
	if r == nil || r.db == nil {
		return Experience{}, false, errors.New("experience: nil store")
	}
	row := r.db.ReadDB().QueryRowContext(ctx,
		`SELECT `+columns+` FROM task_experiences WHERE job_id = ?`, jobID)
	e, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Experience{}, false, nil
	}
	if err != nil {
		return Experience{}, false, err
	}
	return e, true, nil
}

const columns = `id, job_id, project_id, task_id, capability, language, outcome, accepted,
	tests_ran, tests_passed, candidates, repairs, reflection_loops, tokens, wall_ms,
	model_roles_json, operations_json, failure_class, created_at`

type scanner interface {
	Scan(dest ...any) error
}

func scan(s scanner) (Experience, error) {
	var e Experience
	var accepted, ran, passed int
	var rolesJSON, opsJSON, created string
	if err := s.Scan(&e.ID, &e.JobID, &e.ProjectID, &e.TaskID, &e.Capability, &e.Language,
		&e.Outcome, &accepted, &ran, &passed, &e.Candidates, &e.Repairs,
		&e.ReflectionLoops, &e.Tokens, &e.WallMS, &rolesJSON, &opsJSON,
		&e.FailureClass, &created); err != nil {
		return Experience{}, err
	}
	e.Accepted = accepted != 0
	e.TestsRan = ran != 0
	e.TestsPassed = passed != 0
	_ = json.Unmarshal([]byte(rolesJSON), &e.ModelRoles)
	_ = json.Unmarshal([]byte(opsJSON), &e.Operations)
	e.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return e, nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func nonNilOperations(in []cognitive.Operation) []cognitive.Operation {
	if in == nil {
		return []cognitive.Operation{}
	}
	return in
}
