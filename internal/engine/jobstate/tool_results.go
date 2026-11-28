package jobstate

import (
	"context"
	"fmt"
	"time"

	"github.com/tcs76321/athanor/internal/ids"
)

// maxToolResultBytes bounds each captured stream. The pod client already caps
// a stream at 256 KiB; this is the same ceiling at the evidence layer so a
// future executor cannot grow a SQLite row without a visible truncation flag.
const maxToolResultBytes = 256 << 10

// ToolResult is the durable evidence behind one pod command. It is deliberately
// separate from the artifact it may have produced: a failed test run has no
// accepted artifact, but its output is still the post-mortem.
type ToolResult struct {
	ID              string    `json:"id"`
	JobID           string    `json:"job_id"`
	ProjectID       string    `json:"project_id,omitempty"`
	TaskID          string    `json:"task_id,omitempty"`
	Phase           string    `json:"phase"`
	Tool            string    `json:"tool"`
	StepKey         string    `json:"step_key"`
	CandidateIndex  int       `json:"candidate_index"`
	Command         string    `json:"command,omitempty"`
	ExitCode        int       `json:"exit_code"`
	Stdout          string    `json:"stdout"`
	Stderr          string    `json:"stderr"`
	StdoutTruncated bool      `json:"stdout_truncated,omitempty"`
	StderrTruncated bool      `json:"stderr_truncated,omitempty"`
	DurationMS      int64     `json:"duration_ms"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// RecordToolResult upserts one command's evidence. The (job, step_key) unique
// key makes a resumed candidate update the row instead of duplicating it.
func (s *Store) RecordToolResult(ctx context.Context, tr ToolResult) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("jobstate: nil store")
	}
	if tr.JobID == "" || tr.Tool == "" || tr.StepKey == "" {
		return fmt.Errorf("jobstate: tool result needs job, tool, and step key")
	}
	stdout, stdoutCut := boundToolStream(tr.Stdout)
	stderr, stderrCut := boundToolStream(tr.Stderr)
	if tr.ID == "" {
		tr.ID = ids.New()
	}
	_, err := s.db.DB().ExecContext(ctx, `
		INSERT INTO tool_results
			(id, job_id, project_id, task_id, phase, tool, step_key, candidate_index,
			 command, exit_code, stdout, stderr, stdout_truncated, stderr_truncated, duration_ms)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(job_id, step_key) DO UPDATE SET
			project_id = excluded.project_id,
			task_id = excluded.task_id,
			phase = excluded.phase,
			tool = excluded.tool,
			candidate_index = excluded.candidate_index,
			command = excluded.command,
			exit_code = excluded.exit_code,
			stdout = excluded.stdout,
			stderr = excluded.stderr,
			stdout_truncated = excluded.stdout_truncated,
			stderr_truncated = excluded.stderr_truncated,
			duration_ms = excluded.duration_ms,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')`,
		tr.ID, tr.JobID, nullText(tr.ProjectID), nullText(tr.TaskID), tr.Phase,
		tr.Tool, tr.StepKey, tr.CandidateIndex, tr.Command, tr.ExitCode,
		stdout, stderr, boolInt(stdoutCut), boolInt(stderrCut), tr.DurationMS)
	if err != nil {
		return fmt.Errorf("jobstate: recording tool result: %w", err)
	}
	return nil
}

// ToolResultsForJob returns a job's command evidence in creation order.
func (s *Store) ToolResultsForJob(ctx context.Context, jobID string) ([]ToolResult, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT id, job_id, COALESCE(project_id,''), COALESCE(task_id,''), phase, tool,
		       step_key, candidate_index, command, exit_code, stdout, stderr,
		       stdout_truncated, stderr_truncated, duration_ms, created_at, updated_at
		  FROM tool_results WHERE job_id = ? ORDER BY created_at, id`, jobID)
	if err != nil {
		return nil, fmt.Errorf("jobstate: listing tool results: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ToolResult
	for rows.Next() {
		var tr ToolResult
		var stdoutCut, stderrCut int
		var created, updated string
		if err := rows.Scan(&tr.ID, &tr.JobID, &tr.ProjectID, &tr.TaskID, &tr.Phase,
			&tr.Tool, &tr.StepKey, &tr.CandidateIndex, &tr.Command, &tr.ExitCode,
			&tr.Stdout, &tr.Stderr, &stdoutCut, &stderrCut, &tr.DurationMS,
			&created, &updated); err != nil {
			return nil, fmt.Errorf("jobstate: scanning tool result: %w", err)
		}
		tr.StdoutTruncated = stdoutCut != 0
		tr.StderrTruncated = stderrCut != 0
		tr.CreatedAt, _ = time.Parse(time.RFC3339, created)
		tr.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
		out = append(out, tr)
	}
	return out, rows.Err()
}

func boundToolStream(s string) (string, bool) {
	if len(s) <= maxToolResultBytes {
		return s, false
	}
	return s[:maxToolResultBytes], true
}

func nullText(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
