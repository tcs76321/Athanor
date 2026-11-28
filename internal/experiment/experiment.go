// Package experiment is the ADR-0149/ADR-0150 arm ledger. It records one
// measured run per arm — a real job, a benchmark probe, or a counterfactual
// shadow — so a later comparison can ask whether an arm earned its cost.
//
// The package is deliberately separate from strategy_outcomes: a shadow arm
// is not an accepted job, and an experiment can carry a subject/shadow job
// pair. It never executes a job; the runner that creates shadow work is a
// later, durable-step-gated slice.
package experiment

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/tcs76321/athanor/internal/ids"
	"github.com/tcs76321/athanor/internal/store"
)

// Kind is the closed experiment vocabulary.
type Kind string

const (
	KindShadow Kind = "shadow"
	KindAB     Kind = "ab"
	KindProbe  Kind = "probe"
)

// ValidKind reports whether k is a closed-set kind.
func ValidKind(k Kind) bool {
	switch k {
	case KindShadow, KindAB, KindProbe:
		return true
	default:
		return false
	}
}

// Run is one arm's measured outcome.
type Run struct {
	ID           string         `json:"id"`
	Kind         Kind           `json:"kind"`
	ProjectID    string         `json:"project_id,omitempty"`
	TaskID       string         `json:"task_id,omitempty"`
	SubjectJobID string         `json:"subject_job_id,omitempty"`
	ShadowJobID  string         `json:"shadow_job_id,omitempty"`
	Arm          string         `json:"arm"`
	Model        string         `json:"model,omitempty"`
	Tokens       int            `json:"tokens"`
	WallMS       int64          `json:"wall_ms"`
	Score        float64        `json:"score"`
	Accepted     bool           `json:"accepted"`
	Result       string         `json:"result,omitempty"`
	Details      map[string]any `json:"details,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
}

// ArmSummary is one arm's aggregate. Ratios are zero when their denominator is
// zero; that is "not measured yet", not a claim of efficiency.
type ArmSummary struct {
	Arm               string  `json:"arm"`
	Runs              int     `json:"runs"`
	Accepted          int     `json:"accepted"`
	Tokens            int     `json:"tokens"`
	ScoreSum          float64 `json:"score_sum"`
	AcceptRate        float64 `json:"accept_rate"`
	TokensPerAccepted float64 `json:"tokens_per_accepted"`
	ScorePer1MTokens  float64 `json:"score_per_1m_tokens"`
}

// Repo persists experiment runs.
type Repo struct{ store *store.Store }

// NewRepo returns a repo backed by s.
func NewRepo(s *store.Store) *Repo { return &Repo{store: s} }

// Record validates and stores one run.
func (r *Repo) Record(ctx context.Context, run Run) (Run, error) {
	if r == nil || r.store == nil {
		return Run{}, fmt.Errorf("experiment: nil store")
	}
	if !ValidKind(run.Kind) {
		return Run{}, fmt.Errorf("experiment: invalid kind %q (want shadow|ab|probe)", run.Kind)
	}
	if run.Arm == "" {
		return Run{}, fmt.Errorf("experiment: arm is required")
	}
	if run.Tokens < 0 || run.WallMS < 0 {
		return Run{}, fmt.Errorf("experiment: tokens and wall must be non-negative")
	}
	details := run.Details
	if details == nil {
		details = map[string]any{}
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return Run{}, fmt.Errorf("experiment: marshalling details: %w", err)
	}
	id := ids.New()
	if _, err := r.store.DB().ExecContext(ctx, `
		INSERT INTO experiment_runs
			(id, kind, project_id, task_id, subject_job_id, shadow_job_id, arm, model,
			 tokens, wall_ms, score, accepted, result, details_json)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, string(run.Kind), nullIfEmpty(run.ProjectID), nullIfEmpty(run.TaskID),
		nullIfEmpty(run.SubjectJobID), nullIfEmpty(run.ShadowJobID), run.Arm, run.Model,
		run.Tokens, run.WallMS, run.Score, boolInt(run.Accepted), run.Result, string(raw),
	); err != nil {
		return Run{}, fmt.Errorf("experiment: recording run: %w", err)
	}
	run.ID = id
	if run.CreatedAt.IsZero() {
		run.CreatedAt = time.Now().UTC()
	}
	run.Details = details
	return run, nil
}

// List returns the newest runs first. limit <= 0 defaults to 100 and is capped
// at 1000.
func (r *Repo) List(ctx context.Context, limit int) ([]Run, error) {
	if r == nil || r.store == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := r.store.ReadDB().QueryContext(ctx, `
		SELECT id, kind, COALESCE(project_id,''), COALESCE(task_id,''),
		       COALESCE(subject_job_id,''), COALESCE(shadow_job_id,''), arm, model,
		       tokens, wall_ms, score, accepted, result, details_json, created_at
		  FROM experiment_runs
		 ORDER BY created_at DESC, id DESC
		 LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("experiment: listing runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Run
	for rows.Next() {
		var run Run
		var kind, details, created string
		var accepted int
		if err := rows.Scan(&run.ID, &kind, &run.ProjectID, &run.TaskID,
			&run.SubjectJobID, &run.ShadowJobID, &run.Arm, &run.Model,
			&run.Tokens, &run.WallMS, &run.Score, &accepted, &run.Result,
			&details, &created); err != nil {
			return nil, fmt.Errorf("experiment: scanning run: %w", err)
		}
		run.Kind = Kind(kind)
		run.Accepted = accepted != 0
		_ = json.Unmarshal([]byte(details), &run.Details)
		run.CreatedAt, _ = time.Parse(time.RFC3339, created)
		out = append(out, run)
	}
	return out, rows.Err()
}

// Summarize groups runs by arm. The sort is lexical so a report is
// deterministic.
func Summarize(runs []Run) []ArmSummary {
	byArm := map[string]*ArmSummary{}
	for _, run := range runs {
		if run.Arm == "" {
			continue
		}
		a := byArm[run.Arm]
		if a == nil {
			a = &ArmSummary{Arm: run.Arm}
			byArm[run.Arm] = a
		}
		a.Runs++
		if run.Accepted {
			a.Accepted++
		}
		a.Tokens += run.Tokens
		a.ScoreSum += run.Score
	}
	out := make([]ArmSummary, 0, len(byArm))
	for _, a := range byArm {
		a.AcceptRate = ratio(a.Accepted, a.Runs)
		a.TokensPerAccepted = ratio(a.Tokens, a.Accepted)
		a.ScorePer1MTokens = ratioFloat(a.ScoreSum, a.Tokens) * 1_000_000
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Arm < out[j].Arm })
	return out
}

func ratio(n, d int) float64 {
	if d <= 0 {
		return 0
	}
	return float64(n) / float64(d)
}

func ratioFloat(n float64, d int) float64 {
	if d <= 0 {
		return 0
	}
	return n / float64(d)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
