package jobstate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/tcs76321/athanor/internal/ids"
)

// StepState is the closed state of one durable side effect.
type StepState string

const (
	StepPending   StepState = "pending"
	StepRunning   StepState = "running"
	StepDone      StepState = "done"
	StepFailed    StepState = "failed"
	StepUncertain StepState = "uncertain"
)

// Step is one durable side-effect record. Result is the JSON returned when the
// step completed; a caller that sees StepDone may reuse it instead of repeating
// the side effect. An Uncertain row means a crash happened while the side
// effect was in flight and a provider-specific idempotency check is required.
type Step struct {
	ID        string          `json:"id"`
	JobID     string          `json:"job_id"`
	Phase     string          `json:"phase"`
	StepKey   string          `json:"step_key"`
	Action    string          `json:"action"`
	ArgsHash  string          `json:"args_hash,omitempty"`
	State     StepState       `json:"state"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     string          `json:"error,omitempty"`
	Attempts  int             `json:"attempts"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// StepKey derives a stable idempotency key from ordered parts. NUL separators
// keep "ab"+"c" distinct from "a"+"bc"; the digest keeps the key bounded.
func StepKey(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		_, _ = h.Write([]byte(p))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// BeginStep opens a step, or returns the existing row. A previously completed
// row stays Done and keeps its result; a running row becomes Running again
// (after RecoverSteps marked it Uncertain) and its attempt counter increments.
func (s *Store) BeginStep(ctx context.Context, jobID, phase, action, stepKey, argsHash string) (Step, error) {
	if s == nil || s.db == nil {
		return Step{}, fmt.Errorf("jobstate: nil store")
	}
	if jobID == "" || stepKey == "" || action == "" {
		return Step{}, fmt.Errorf("jobstate: step needs job, key, and action")
	}
	if _, err := s.db.DB().ExecContext(ctx, `
		INSERT INTO job_steps (id, job_id, phase, step_key, action, args_hash, state, attempts)
		VALUES (?, ?, ?, ?, ?, ?, 'running', 1)
		ON CONFLICT(job_id, step_key) DO UPDATE SET
			attempts = job_steps.attempts + 1,
			args_hash = CASE WHEN excluded.args_hash = '' THEN job_steps.args_hash ELSE excluded.args_hash END,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now'),
			state = CASE WHEN job_steps.state = 'done' THEN 'done' ELSE 'running' END`,
		ids.New(), jobID, phase, stepKey, action, argsHash); err != nil {
		return Step{}, fmt.Errorf("jobstate: beginning step: %w", err)
	}
	return s.GetStep(ctx, jobID, stepKey)
}

// FinishStep records a completed result. A completed step is immutable: a
// second finish is a no-op so a duplicate terminal path cannot rewrite evidence.
func (s *Store) FinishStep(ctx context.Context, jobID, stepKey string, result any) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("jobstate: nil store")
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("jobstate: marshalling step result: %w", err)
	}
	if len(raw) == 0 || string(raw) == "null" {
		raw = []byte("{}")
	}
	res, err := s.db.DB().ExecContext(ctx, `
		UPDATE job_steps
		   SET state = 'done', result_json = ?, error = '', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
		 WHERE job_id = ? AND step_key = ? AND state <> 'done'`,
		string(raw), jobID, stepKey)
	if err != nil {
		return fmt.Errorf("jobstate: finishing step: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Already Done is the only legitimate no-op; a missing row is an error.
		step, gerr := s.GetStep(ctx, jobID, stepKey)
		if gerr != nil {
			return fmt.Errorf("jobstate: finishing step: %w", gerr)
		}
		if step.State != StepDone {
			return fmt.Errorf("jobstate: step %s is %s, not done", stepKey, step.State)
		}
	}
	return nil
}

// FailStep records a failed attempt. A later BeginStep may retry it.
func (s *Store) FailStep(ctx context.Context, jobID, stepKey, reason string) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("jobstate: nil store")
	}
	res, err := s.db.DB().ExecContext(ctx, `
		UPDATE job_steps
		   SET state = 'failed', error = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
		 WHERE job_id = ? AND step_key = ? AND state <> 'done'`,
		reason, jobID, stepKey)
	if err != nil {
		return fmt.Errorf("jobstate: failing step: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("jobstate: no open step %s", stepKey)
	}
	return nil
}

// RecoverSteps marks every running step for a job Uncertain. A boot recovery
// calls this before re-enqueueing, so a step interrupted mid-side-effect is
// visible to the resumed phase instead of looking complete.
func (s *Store) RecoverSteps(ctx context.Context, jobID string) (int, error) {
	if s == nil || s.db == nil {
		return 0, nil
	}
	res, err := s.db.DB().ExecContext(ctx, `
		UPDATE job_steps
		   SET state = 'uncertain', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
		 WHERE job_id = ? AND state = 'running'`, jobID)
	if err != nil {
		return 0, fmt.Errorf("jobstate: recovering steps: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// GetStep loads one step by job and key.
func (s *Store) GetStep(ctx context.Context, jobID, stepKey string) (Step, error) {
	if s == nil || s.db == nil {
		return Step{}, fmt.Errorf("jobstate: nil store")
	}
	row := s.db.DB().QueryRowContext(ctx, `
		SELECT id, job_id, phase, step_key, action, args_hash, state,
		       result_json, error, attempts, created_at, updated_at
		  FROM job_steps WHERE job_id = ? AND step_key = ?`, jobID, stepKey)
	return scanStep(row)
}

// StepsForJob lists a job's steps oldest first. It is the inspector/read path.
func (s *Store) StepsForJob(ctx context.Context, jobID string) ([]Step, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT id, job_id, phase, step_key, action, args_hash, state,
		       result_json, error, attempts, created_at, updated_at
		  FROM job_steps WHERE job_id = ? ORDER BY created_at, id`, jobID)
	if err != nil {
		return nil, fmt.Errorf("jobstate: listing steps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Step
	for rows.Next() {
		step, err := scanStep(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, step)
	}
	return out, rows.Err()
}

type stepScanner interface{ Scan(...any) error }

func scanStep(row stepScanner) (Step, error) {
	var step Step
	var state, result, created, updated string
	if err := row.Scan(&step.ID, &step.JobID, &step.Phase, &step.StepKey, &step.Action,
		&step.ArgsHash, &state, &result, &step.Error, &step.Attempts, &created, &updated); err != nil {
		if err == sql.ErrNoRows {
			return Step{}, sql.ErrNoRows
		}
		return Step{}, fmt.Errorf("jobstate: scanning step: %w", err)
	}
	step.State = StepState(state)
	step.Result = json.RawMessage(result)
	step.CreatedAt, _ = time.Parse(time.RFC3339, created)
	step.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return step, nil
}
