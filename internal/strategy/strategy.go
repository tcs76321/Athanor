// Package strategy implements §13.3 strategy capture (ROADMAP M6-T10):
// a StrategyProfile recorded at job start from the persona plan (zero
// inference) and an immutable StrategyOutcome at job end. The
// strategy_insights table (T11) is created here but mined in M6-T11.
package strategy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/tcs76321/athanor/internal/cognitive"
	"github.com/tcs76321/athanor/internal/ids"
	"github.com/tcs76321/athanor/internal/store"
)

var ErrNotFound = errors.New("strategy: record not found")

// Results (§13.3).
const (
	ResultAcceptedNew      = "accepted_new"
	ResultAcceptedPrevious = "accepted_previous"
	ResultRejected         = "rejected"
	ResultFailed           = "failed"
	ResultCancelled        = "cancelled"
)

// ValidResult reports whether r is a §13.3 outcome result.
func ValidResult(r string) bool {
	switch r {
	case ResultAcceptedNew, ResultAcceptedPrevious, ResultRejected, ResultFailed, ResultCancelled:
		return true
	default:
		return false
	}
}

// SignatureEntry is one executed phase's strategy (§13.3).
type SignatureEntry struct {
	Phase          string  `json:"phase"`
	Persona        string  `json:"persona"`
	Temperature    float64 `json:"temperature"`
	PromptTemplate string  `json:"prompt_template,omitempty"`
	Candidates     int     `json:"candidates,omitempty"`
}

// TaskFeatures classifies the task (§13.3). Zero inference: fields the
// engine cannot derive are left empty.
type TaskFeatures struct {
	TaskType       string `json:"task_type,omitempty"`
	DifficultyHint string `json:"difficulty_hint,omitempty"`
}

// Profile is one persisted StrategyProfile.
type Profile struct {
	ID                string
	JobID             string
	ProjectID         string
	Archetype         string
	ExplorationPathID string
	Signature         []SignatureEntry
	TaskFeatures      TaskFeatures
	CreatedAt         time.Time
}

// Outcome is one persisted, immutable StrategyOutcome.
type Outcome struct {
	ID                  string
	JobID               string
	StrategyProfileID   string
	Result              string
	Score               float64
	EvaluatorConfidence float64
	Retries             int
	ReflectionLoops     int
	// Candidates is the actual number of divergence candidates generated in
	// the first cycle. It may differ from the profile's planned count because
	// one-shot-first, the non-code cap, or a measured panel changed it.
	Candidates int
	TokenCost  int
	WallTime   time.Duration
	// Operations is the executed cognitive trajectory (M8-T7): the ordered
	// operations that ran, with attributed cost and grounded verdicts.
	Operations []cognitive.Operation
	// ThinkArm is the dominant generation reasoning arm for the job ("off",
	// "on", "low", "medium", "high", or "" when none was recorded). S4 keeps
	// the arm with the outcome so a later selection layer can estimate uplift
	// without re-reading the event log.
	ThinkArm string
	// ReasoningTokens is the estimated hidden-reasoning spend (ADR-0090 S0).
	ReasoningTokens int
	// DeliberateUnits, Refines, and Reframes describe what the regulator
	// actually spent: proposed deliberate units, refine moves, reframe moves.
	DeliberateUnits int
	Refines         int
	Reframes        int
	CreatedAt       time.Time
}

// Repo persists strategy records.
type Repo struct{ store *store.Store }

// NewRepo returns a repo backed by s.
func NewRepo(s *store.Store) *Repo { return &Repo{store: s} }

// CreateProfile records a job's profile. It is idempotent: a second call for
// the same job leaves the first record untouched (UNIQUE(job_id)).
func (r *Repo) CreateProfile(ctx context.Context, p Profile) (Profile, error) {
	if p.JobID == "" || p.ProjectID == "" {
		return Profile{}, fmt.Errorf("strategy: profile needs job_id and project_id")
	}
	sig, err := json.Marshal(nonNilSignature(p.Signature))
	if err != nil {
		return Profile{}, fmt.Errorf("marshalling signature: %w", err)
	}
	features, err := json.Marshal(p.TaskFeatures)
	if err != nil {
		return Profile{}, fmt.Errorf("marshalling task features: %w", err)
	}
	if _, err := r.store.DB().ExecContext(ctx,
		`INSERT INTO strategy_profiles (id, job_id, project_id, archetype, exploration_path_id, signature_json, task_features_json)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(job_id) DO NOTHING`,
		ids.New(), p.JobID, p.ProjectID, p.Archetype, nullIfEmpty(p.ExplorationPathID),
		string(sig), string(features),
	); err != nil {
		return Profile{}, fmt.Errorf("inserting strategy profile: %w", err)
	}
	return r.GetProfileByJob(ctx, p.JobID)
}

// SetTaskFeatures updates a profile's task classification after planning has
// produced the difficulty hint. It is idempotent and does not change the
// profile's signature or creation time.
func (r *Repo) SetTaskFeatures(ctx context.Context, jobID string, f TaskFeatures) error {
	raw, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("marshalling task features: %w", err)
	}
	res, err := r.store.DB().ExecContext(ctx,
		`UPDATE strategy_profiles SET task_features_json = ? WHERE job_id = ?`,
		string(raw), jobID)
	if err != nil {
		return fmt.Errorf("updating strategy task features: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: no profile for job %s", ErrNotFound, jobID)
	}
	return nil
}

func nonNilSignature(s []SignatureEntry) []SignatureEntry {
	if s == nil {
		return []SignatureEntry{}
	}
	return s
}

// GetProfileByJob loads a job's profile.
func (r *Repo) GetProfileByJob(ctx context.Context, jobID string) (Profile, error) {
	row := r.store.DB().QueryRowContext(ctx,
		`SELECT id, job_id, project_id, archetype, COALESCE(exploration_path_id, ''), signature_json, task_features_json, created_at
		 FROM strategy_profiles WHERE job_id = ?`, jobID)
	var p Profile
	var sigJSON, featJSON, createdAt string
	err := row.Scan(&p.ID, &p.JobID, &p.ProjectID, &p.Archetype, &p.ExplorationPathID, &sigJSON, &featJSON, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{}, fmt.Errorf("%w: no profile for job %s", ErrNotFound, jobID)
	}
	if err != nil {
		return Profile{}, fmt.Errorf("loading strategy profile: %w", err)
	}
	if err := json.Unmarshal([]byte(sigJSON), &p.Signature); err != nil {
		return Profile{}, fmt.Errorf("decoding signature: %w", err)
	}
	if err := json.Unmarshal([]byte(featJSON), &p.TaskFeatures); err != nil {
		return Profile{}, fmt.Errorf("decoding task features: %w", err)
	}
	if p.CreatedAt, err = parseTS(createdAt); err != nil {
		return Profile{}, err
	}
	return p, nil
}

// CreateOutcome records a job's immutable outcome, linked to its profile. It
// is idempotent (UNIQUE(job_id)); the profile must exist.
func (r *Repo) CreateOutcome(ctx context.Context, o Outcome) (Outcome, error) {
	if o.JobID == "" {
		return Outcome{}, fmt.Errorf("strategy: outcome needs job_id")
	}
	if !ValidResult(o.Result) {
		return Outcome{}, fmt.Errorf("strategy: invalid outcome result %q", o.Result)
	}
	profile, err := r.GetProfileByJob(ctx, o.JobID)
	if err != nil {
		return Outcome{}, fmt.Errorf("strategy: outcome requires a profile: %w", err)
	}
	ops, err := json.Marshal(nonNilOperations(o.Operations))
	if err != nil {
		return Outcome{}, fmt.Errorf("marshalling operations: %w", err)
	}
	if _, err := r.store.DB().ExecContext(ctx,
		`INSERT INTO strategy_outcomes
		   (id, job_id, strategy_profile_id, result, score, evaluator_confidence, retries, reflection_loops, candidates, token_cost, wall_time_ms, operations_json,
		    think_arm, reasoning_tokens, deliberate_units, refines, reframes)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(job_id) DO NOTHING`,
		ids.New(), o.JobID, profile.ID, o.Result, o.Score, o.EvaluatorConfidence,
		o.Retries, o.ReflectionLoops, o.Candidates, o.TokenCost, o.WallTime.Milliseconds(), string(ops),
		o.ThinkArm, o.ReasoningTokens, o.DeliberateUnits, o.Refines, o.Reframes,
	); err != nil {
		return Outcome{}, fmt.Errorf("inserting strategy outcome: %w", err)
	}
	return r.GetOutcomeByJob(ctx, o.JobID)
}

// GetOutcomeByJob loads a job's outcome.
func (r *Repo) GetOutcomeByJob(ctx context.Context, jobID string) (Outcome, error) {
	row := r.store.DB().QueryRowContext(ctx,
		`SELECT id, job_id, strategy_profile_id, result, score, evaluator_confidence, retries, reflection_loops, candidates, token_cost, wall_time_ms, operations_json,
		        think_arm, reasoning_tokens, deliberate_units, refines, reframes, created_at
		 FROM strategy_outcomes WHERE job_id = ?`, jobID)
	var o Outcome
	var createdAt, opsJSON string
	var wallMS int64
	err := row.Scan(&o.ID, &o.JobID, &o.StrategyProfileID, &o.Result, &o.Score, &o.EvaluatorConfidence,
		&o.Retries, &o.ReflectionLoops, &o.Candidates, &o.TokenCost, &wallMS, &opsJSON,
		&o.ThinkArm, &o.ReasoningTokens, &o.DeliberateUnits, &o.Refines, &o.Reframes, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Outcome{}, fmt.Errorf("%w: no outcome for job %s", ErrNotFound, jobID)
	}
	if err != nil {
		return Outcome{}, fmt.Errorf("loading strategy outcome: %w", err)
	}
	o.WallTime = time.Duration(wallMS) * time.Millisecond
	if err := json.Unmarshal([]byte(opsJSON), &o.Operations); err != nil {
		return Outcome{}, fmt.Errorf("decoding operations: %w", err)
	}
	if o.CreatedAt, err = parseTS(createdAt); err != nil {
		return Outcome{}, err
	}
	return o, nil
}

// ListOutcomes returns outcomes, newest first (limit <= 0 means no limit).
func (r *Repo) ListOutcomes(ctx context.Context, limit int) ([]Outcome, error) {
	q := `SELECT id, job_id, strategy_profile_id, result, score, evaluator_confidence, retries, reflection_loops, candidates, token_cost, wall_time_ms, operations_json,
	             think_arm, reasoning_tokens, deliberate_units, refines, reframes, created_at
	      FROM strategy_outcomes ORDER BY created_at DESC, id DESC`
	if limit > 0 {
		q += fmt.Sprintf(` LIMIT %d`, limit)
	}
	rows, err := r.store.DB().QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("listing strategy outcomes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Outcome
	for rows.Next() {
		var o Outcome
		var createdAt, opsJSON string
		var wallMS int64
		if err := rows.Scan(&o.ID, &o.JobID, &o.StrategyProfileID, &o.Result, &o.Score, &o.EvaluatorConfidence,
			&o.Retries, &o.ReflectionLoops, &o.Candidates, &o.TokenCost, &wallMS, &opsJSON,
			&o.ThinkArm, &o.ReasoningTokens, &o.DeliberateUnits, &o.Refines, &o.Reframes, &createdAt); err != nil {
			return nil, err
		}
		o.WallTime = time.Duration(wallMS) * time.Millisecond
		if err := json.Unmarshal([]byte(opsJSON), &o.Operations); err != nil {
			return nil, err
		}
		t, err := parseTS(createdAt)
		if err != nil {
			return nil, err
		}
		o.CreatedAt = t
		out = append(out, o)
	}
	return out, rows.Err()
}

// RecentStats returns the number of recent outcomes for an archetype and the
// fraction that were accepted-new. It is the F4-T2 familiarity signal: a
// class with enough samples at a high accept rate can be treated as easy.
// limit <= 0 defaults to 20.
func (r *Repo) RecentStats(ctx context.Context, archetype string, limit int) (int, float64, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.store.DB().QueryContext(ctx,
		`SELECT o.result FROM strategy_outcomes o
		 JOIN strategy_profiles p ON p.id = o.strategy_profile_id
		 WHERE p.archetype = ?
		 ORDER BY o.created_at DESC, o.id DESC LIMIT ?`,
		archetype, limit)
	if err != nil {
		return 0, 0, fmt.Errorf("recent stats: %w", err)
	}
	defer func() { _ = rows.Close() }()
	samples, accepted := 0, 0
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			return 0, 0, err
		}
		samples++
		if result == ResultAcceptedNew {
			accepted++
		}
	}
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	if samples == 0 {
		return 0, 0, nil
	}
	return samples, float64(accepted) / float64(samples), nil
}

// CandidateStat is one candidate-count arm's observed outcomes for a task
// class. It feeds the learned selection policy (ADR-0110): how often the arm
// ran and how often it produced an accepted-new artifact.
type CandidateStat struct {
	Candidates int
	Samples    int
	Accepted   int
}

// CandidateStats groups recent outcomes for an archetype by the divergence
// phase's candidate count. The signature is written at job start, so this is
// the actual arm that ran, not a reconstructed one. A profile without a
// divergence entry or without a positive candidate count is ignored.
func (r *Repo) CandidateStats(ctx context.Context, archetype string, limit int) ([]CandidateStat, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := r.store.DB().QueryContext(ctx,
		`SELECT p.signature_json, o.result, o.candidates
		   FROM strategy_outcomes o
		   JOIN strategy_profiles p ON p.id = o.strategy_profile_id
		  WHERE p.archetype = ?
		  ORDER BY o.created_at DESC, o.id DESC
		  LIMIT ?`, archetype, limit)
	if err != nil {
		return nil, fmt.Errorf("candidate stats: %w", err)
	}
	defer func() { _ = rows.Close() }()

	byCount := map[int]*CandidateStat{}
	for rows.Next() {
		var rawSignature, result string
		var outcomeCandidates int
		if err := rows.Scan(&rawSignature, &result, &outcomeCandidates); err != nil {
			return nil, err
		}
		candidates := outcomeCandidates
		if candidates <= 0 {
			// Legacy rows predate the outcome arm column; fall back to the
			// planned count in the profile.
			var signature []SignatureEntry
			if json.Unmarshal([]byte(rawSignature), &signature) != nil {
				continue
			}
			for _, entry := range signature {
				if entry.Phase == "diverging" && entry.Candidates > 0 {
					candidates = entry.Candidates
					break
				}
			}
		}
		if candidates <= 0 {
			continue
		}
		stat := byCount[candidates]
		if stat == nil {
			stat = &CandidateStat{Candidates: candidates}
			byCount[candidates] = stat
		}
		stat.Samples++
		if result == ResultAcceptedNew {
			stat.Accepted++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]CandidateStat, 0, len(byCount))
	for _, stat := range byCount {
		out = append(out, *stat)
	}
	// Deterministic order: ascending candidate count.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Candidates < out[j-1].Candidates; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, nil
}

// Backfill creates a default profile and a derived outcome for terminal jobs
// that predate capture (§13.3). It returns how many outcomes it created.
//
// The store holds a single connection, so the job rows are drained before any
// insert.
func (r *Repo) Backfill(ctx context.Context) (int, error) {
	rows, err := r.store.DB().QueryContext(ctx,
		`SELECT j.id, j.project_id, j.state, COALESCE(json_extract(p.capabilities_json, '$[0]'), 'document')
		 FROM jobs j JOIN projects p ON p.id = j.project_id
		 WHERE j.state IN ('completed','failed','cancelled')
		   AND NOT EXISTS (SELECT 1 FROM strategy_profiles p2 WHERE p2.job_id = j.id)
		 ORDER BY j.created_at ASC, j.id ASC`)
	if err != nil {
		return 0, fmt.Errorf("listing backfill jobs: %w", err)
	}
	type legacy struct{ id, projectID, state, archetype string }
	var pending []legacy
	for rows.Next() {
		var l legacy
		if err := rows.Scan(&l.id, &l.projectID, &l.state, &l.archetype); err != nil {
			_ = rows.Close()
			return 0, err
		}
		pending = append(pending, l)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, err
	}
	_ = rows.Close()

	created := 0
	for _, l := range pending {
		// known-issues M15: use the project's real archetype, not a synthetic
		// "legacy" bucket that would distort per-archetype baselines.
		if _, err := r.CreateProfile(ctx, Profile{JobID: l.id, ProjectID: l.projectID, Archetype: l.archetype}); err != nil {
			return created, err
		}
		result := ResultRejected
		switch l.state {
		case "completed":
			result = ResultAcceptedNew
		case "failed":
			result = ResultFailed
		case "cancelled":
			result = ResultCancelled
		}
		if _, err := r.CreateOutcome(ctx, Outcome{JobID: l.id, Result: result}); err != nil {
			return created, err
		}
		created++
	}
	return created, nil
}

func parseTS(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("parsing strategy timestamp %q: %w", s, err)
	}
	return t, nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
