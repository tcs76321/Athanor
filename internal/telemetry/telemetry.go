// Package telemetry is the read-only cost and quality projection for terminal
// jobs (ADR-0149). It joins the immutable audit trail the engine already
// writes — llm_call and mechanism events, strategy outcomes, evaluation
// records, accepted artifacts, and job state — into one report.
//
// It never writes, never calls a model, and never changes acceptance or
// scheduling. The report is intentionally honest about missing data: a missing
// score is zero, not an inferred value, and the rows it counted are included so
// a reader can see the denominator.
package telemetry

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/tcs76321/athanor/internal/store"
)

// DefaultMaxJobs bounds one report. A 24-hour window on a busy host is far
// below this; the bound keeps an unbounded window from loading the whole event
// log into memory.
const DefaultMaxJobs = 2000

// TimeLayout matches the timestamp shape written by SQLite's
// strftime('%Y-%m-%dT%H:%M:%fZ') and by the job repository.
const TimeLayout = "2006-01-02T15:04:05.000Z"

// PhaseCost is one dialectical phase's share of a job's model spend.
type PhaseCost struct {
	Calls            int `json:"calls"`
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	ReasoningTokens  int `json:"reasoning_tokens"`
	Tokens           int `json:"tokens"`
}

// JobCost is one terminal job's cost and grounded outcome. Result is the
// strategy outcome ("accepted_new", "accepted_previous", "rejected", "failed",
// "cancelled"); when no outcome exists it falls back to the job state, with
// "accepted_new" substituted when an accepted artifact exists.
type JobCost struct {
	JobID            string               `json:"job_id"`
	ProjectID        string               `json:"project_id"`
	State            string               `json:"state"`
	Result           string               `json:"result"`
	FinishedAt       string               `json:"finished_at,omitempty"`
	PromptTokens     int                  `json:"prompt_tokens"`
	CompletionTokens int                  `json:"completion_tokens"`
	ReasoningTokens  int                  `json:"reasoning_tokens"`
	Tokens           int                  `json:"tokens"`
	WallMS           int64                `json:"wall_ms"`
	Candidates       int                  `json:"candidates"`
	Cycles           int                  `json:"cycles"`
	Repairs          int                  `json:"repairs"`
	Reflections      int                  `json:"reflections"`
	MemoryHits       int                  `json:"memory_hits"`
	Score            float64              `json:"score"`
	Verdict          string               `json:"verdict,omitempty"`
	Phases           map[string]PhaseCost `json:"phases,omitempty"`
	Models           map[string]ModelCost `json:"models,omitempty"`
}

// ModelCost is one model's share of the window's spend.
type ModelCost struct {
	Calls  int `json:"calls"`
	Tokens int `json:"tokens"`
}

// Report is the window's cost and quality summary. The ratios are zero when
// their denominator is zero; that is a "not measurable yet" result, not a
// claim of perfect efficiency.
type Report struct {
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`

	Jobs             int `json:"jobs"`
	Completed        int `json:"completed"`
	AcceptedNew      int `json:"accepted_new"`
	AcceptedPrevious int `json:"accepted_previous"`
	Failed           int `json:"failed"`
	Cancelled        int `json:"cancelled"`

	PromptTokens     int   `json:"prompt_tokens"`
	CompletionTokens int   `json:"completion_tokens"`
	ReasoningTokens  int   `json:"reasoning_tokens"`
	Tokens           int   `json:"tokens"`
	WallMS           int64 `json:"wall_ms"`

	// TokensPerAccepted is the token spend divided by accepted-new artifacts.
	TokensPerAccepted float64 `json:"tokens_per_accepted"`
	// AcceptedPer1MTokens is the inverse rate, normalized for readability.
	AcceptedPer1MTokens float64 `json:"accepted_per_1m_tokens"`
	// QualityPer1MTokens is the sum of accepted-new scores per million tokens.
	QualityPer1MTokens float64 `json:"quality_per_1m_tokens"`
	// AvgAcceptedScore is the mean score of accepted-new artifacts.
	AvgAcceptedScore float64 `json:"avg_accepted_score"`

	Phases   map[string]PhaseCost `json:"phases"`
	Models   map[string]ModelCost `json:"models"`
	Verdicts map[string]int       `json:"verdicts"`
	Rows     []JobCost            `json:"rows,omitempty"`
}

// Options bounds a report.
type Options struct {
	MaxJobs int
}

// Build returns the cost and quality report for terminal jobs whose
// updated_at is in [since, until). A zero until means now; a zero since means
// the 24 hours before until.
func Build(ctx context.Context, st *store.Store, since, until time.Time) (Report, error) {
	return BuildWithOptions(ctx, st, since, until, Options{})
}

// BuildWithOptions is Build with an explicit bound.
func BuildWithOptions(ctx context.Context, st *store.Store, since, until time.Time, opts Options) (Report, error) {
	if until.IsZero() {
		until = time.Now().UTC()
	}
	if since.IsZero() {
		since = until.Add(-24 * time.Hour)
	}
	if !since.Before(until) {
		return Report{}, fmt.Errorf("telemetry: window start %s must be before end %s",
			since.Format(time.RFC3339), until.Format(time.RFC3339))
	}
	// SQLite timestamps carry millisecond precision. Truncate the start down
	// and round the end up to the next millisecond so a job written in the
	// same millisecond as the window end is not excluded by a text compare.
	since = since.UTC().Truncate(time.Millisecond)
	until = until.UTC().Truncate(time.Millisecond).Add(time.Millisecond)
	if opts.MaxJobs <= 0 {
		opts.MaxJobs = DefaultMaxJobs
	}
	if st == nil {
		return Summarize(since, until, nil), nil
	}

	jobs, err := loadJobs(ctx, st, since, until, opts.MaxJobs)
	if err != nil {
		return Report{}, err
	}
	if len(jobs) == 0 {
		return Summarize(since, until, jobs), nil
	}

	index := make(map[string]int, len(jobs))
	for i := range jobs {
		index[jobs[i].JobID] = i
	}

	if err := loadOutcomes(ctx, st, since, until, index, jobs); err != nil {
		return Report{}, err
	}
	if err := loadEvaluations(ctx, st, since, until, index, jobs); err != nil {
		return Report{}, err
	}
	accepted, err := loadAcceptedArtifacts(ctx, st, since, until, index)
	if err != nil {
		return Report{}, err
	}
	if err := loadEvents(ctx, st, since, until, index, jobs); err != nil {
		return Report{}, err
	}

	for i := range jobs {
		if accepted[jobs[i].JobID] > 0 && jobs[i].Result == jobs[i].State {
			jobs[i].Result = "accepted_new"
		}
	}
	return Summarize(since, until, jobs), nil
}

// Summarize aggregates already-loaded rows. It is exported for tests and for
// callers that build rows from another evidence source.
func Summarize(since, until time.Time, rows []JobCost) Report {
	out := Report{
		Since:    since.UTC(),
		Until:    until.UTC(),
		Phases:   map[string]PhaseCost{},
		Models:   map[string]ModelCost{},
		Verdicts: map[string]int{},
		Rows:     rows,
	}
	var scoreSum float64
	for i := range rows {
		r := &rows[i]
		out.Jobs++
		switch r.State {
		case "completed":
			out.Completed++
		case "failed":
			out.Failed++
		case "cancelled":
			out.Cancelled++
		}
		switch r.Result {
		case "accepted_new":
			out.AcceptedNew++
			scoreSum += r.Score
		case "accepted_previous":
			out.AcceptedPrevious++
		}
		out.PromptTokens += r.PromptTokens
		out.CompletionTokens += r.CompletionTokens
		out.ReasoningTokens += r.ReasoningTokens
		tokens := r.Tokens
		if tokens == 0 {
			tokens = r.PromptTokens + r.CompletionTokens
		}
		out.Tokens += tokens
		out.WallMS += r.WallMS
		if r.Verdict != "" {
			out.Verdicts[r.Verdict]++
		}
		for phase, pc := range r.Phases {
			agg := out.Phases[phase]
			agg.Calls += pc.Calls
			agg.PromptTokens += pc.PromptTokens
			agg.CompletionTokens += pc.CompletionTokens
			agg.ReasoningTokens += pc.ReasoningTokens
			agg.Tokens += pc.Tokens
			out.Phases[phase] = agg
		}
		for model, mc := range r.Models {
			agg := out.Models[model]
			agg.Calls += mc.Calls
			agg.Tokens += mc.Tokens
			out.Models[model] = agg
		}
	}
	out.TokensPerAccepted = ratio(out.Tokens, out.AcceptedNew)
	out.AcceptedPer1MTokens = ratio(out.AcceptedNew, out.Tokens) * 1_000_000
	out.QualityPer1MTokens = ratioFloat(scoreSum, out.Tokens) * 1_000_000
	out.AvgAcceptedScore = ratioFloat(scoreSum, out.AcceptedNew)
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

func loadJobs(ctx context.Context, st *store.Store, since, until time.Time, max int) ([]JobCost, error) {
	rows, err := st.ReadDB().QueryContext(ctx, `
		SELECT id, project_id, state, COALESCE(started_at, ''), COALESCE(finished_at, '')
		  FROM jobs
		 WHERE state IN ('completed','failed','cancelled')
		   AND updated_at >= ? AND updated_at < ?
		 ORDER BY updated_at DESC, id DESC
		 LIMIT ?`,
		windowTime(since), windowTime(until), max)
	if err != nil {
		return nil, fmt.Errorf("telemetry: listing terminal jobs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []JobCost
	for rows.Next() {
		var j JobCost
		var started, finished string
		if err := rows.Scan(&j.JobID, &j.ProjectID, &j.State, &started, &finished); err != nil {
			return nil, fmt.Errorf("telemetry: scanning job: %w", err)
		}
		j.Result = j.State
		j.FinishedAt = finished
		if started != "" && finished != "" {
			if st, err := parseTime(started); err == nil {
				if ft, err := parseTime(finished); err == nil {
					j.WallMS = ft.Sub(st).Milliseconds()
				}
			}
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("telemetry: iterating jobs: %w", err)
	}
	return out, nil
}

func loadOutcomes(ctx context.Context, st *store.Store, since, until time.Time,
	index map[string]int, jobs []JobCost) error {

	rows, err := st.ReadDB().QueryContext(ctx, `
		SELECT o.job_id, o.result, o.score, o.token_cost
		  FROM strategy_outcomes o
		  JOIN jobs j ON j.id = o.job_id
		 WHERE j.state IN ('completed','failed','cancelled')
		   AND j.updated_at >= ? AND j.updated_at < ?`,
		windowTime(since), windowTime(until))
	if err != nil {
		return fmt.Errorf("telemetry: listing outcomes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var jobID, result string
		var score float64
		var tokens int
		if err := rows.Scan(&jobID, &result, &score, &tokens); err != nil {
			return fmt.Errorf("telemetry: scanning outcome: %w", err)
		}
		i, ok := index[jobID]
		if !ok {
			continue
		}
		if result != "" {
			jobs[i].Result = result
		}
		if score > jobs[i].Score {
			jobs[i].Score = score
		}
		if jobs[i].Tokens == 0 && tokens > 0 {
			jobs[i].Tokens = tokens
		}
	}
	return rows.Err()
}

func loadEvaluations(ctx context.Context, st *store.Store, since, until time.Time,
	index map[string]int, jobs []JobCost) error {

	rows, err := st.ReadDB().QueryContext(ctx, `
		SELECT e.job_id, MAX(e.score)
		  FROM evaluation_records e
		  JOIN jobs j ON j.id = e.job_id
		 WHERE j.state IN ('completed','failed','cancelled')
		   AND j.updated_at >= ? AND j.updated_at < ?
		 GROUP BY e.job_id`,
		windowTime(since), windowTime(until))
	if err != nil {
		return fmt.Errorf("telemetry: listing evaluation scores: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var jobID string
		var score sql.NullFloat64
		if err := rows.Scan(&jobID, &score); err != nil {
			return fmt.Errorf("telemetry: scanning evaluation score: %w", err)
		}
		i, ok := index[jobID]
		if ok && score.Valid && score.Float64 > jobs[i].Score {
			jobs[i].Score = score.Float64
		}
	}
	return rows.Err()
}

func loadAcceptedArtifacts(ctx context.Context, st *store.Store, since, until time.Time,
	index map[string]int) (map[string]int, error) {

	rows, err := st.ReadDB().QueryContext(ctx, `
		SELECT a.job_id, COUNT(*)
		  FROM artifacts a
		  JOIN jobs j ON j.id = a.job_id
		 WHERE a.status = 'accepted'
		   AND j.state IN ('completed','failed','cancelled')
		   AND j.updated_at >= ? AND j.updated_at < ?
		 GROUP BY a.job_id`,
		windowTime(since), windowTime(until))
	if err != nil {
		return nil, fmt.Errorf("telemetry: listing accepted artifacts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var jobID string
		var n int
		if err := rows.Scan(&jobID, &n); err != nil {
			return nil, fmt.Errorf("telemetry: scanning accepted artifacts: %w", err)
		}
		if _, ok := index[jobID]; ok {
			out[jobID] = n
		}
	}
	return out, rows.Err()
}

func loadEvents(ctx context.Context, st *store.Store, since, until time.Time,
	index map[string]int, jobs []JobCost) error {

	rows, err := st.ReadDB().QueryContext(ctx, `
		SELECT e.job_id, e.data_json
		  FROM events e
		  JOIN jobs j ON j.id = e.job_id
		 WHERE j.state IN ('completed','failed','cancelled')
		   AND j.updated_at >= ? AND j.updated_at < ?`,
		windowTime(since), windowTime(until))
	if err != nil {
		return fmt.Errorf("telemetry: listing job events: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var jobID, raw string
		if err := rows.Scan(&jobID, &raw); err != nil {
			return fmt.Errorf("telemetry: scanning event: %w", err)
		}
		i, ok := index[jobID]
		if !ok {
			continue
		}
		var d eventData
		if json.Unmarshal([]byte(raw), &d) != nil {
			continue // evidence is trusted, but a malformed row must not fail the report
		}
		applyEvent(&jobs[i], d)
	}
	return rows.Err()
}

type eventData struct {
	Event            string `json:"event"`
	Phase            string `json:"phase"`
	Model            string `json:"model"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	ReasoningTokens  int    `json:"reasoning_tokens"`
	Candidates       int    `json:"candidates"`
	Hits             int    `json:"hits"`
	Verdict          string `json:"verdict"`
}

func applyEvent(j *JobCost, d eventData) {
	switch d.Event {
	case "llm_call":
		if j.Phases == nil {
			j.Phases = map[string]PhaseCost{}
		}
		if j.Models == nil {
			j.Models = map[string]ModelCost{}
		}
		phase := d.Phase
		if phase == "" {
			phase = "unknown"
		}
		model := d.Model
		if model == "" {
			model = "unknown"
		}
		pc := j.Phases[phase]
		pc.Calls++
		pc.PromptTokens += d.PromptTokens
		pc.CompletionTokens += d.CompletionTokens
		pc.ReasoningTokens += d.ReasoningTokens
		pc.Tokens += d.PromptTokens + d.CompletionTokens
		j.Phases[phase] = pc
		mc := j.Models[model]
		mc.Calls++
		mc.Tokens += d.PromptTokens + d.CompletionTokens
		j.Models[model] = mc
		j.PromptTokens += d.PromptTokens
		j.CompletionTokens += d.CompletionTokens
		j.ReasoningTokens += d.ReasoningTokens
		j.Tokens += d.PromptTokens + d.CompletionTokens
	case "divergence_start":
		j.Cycles++
		j.Candidates += d.Candidates
	case "self_refine":
		j.Repairs++
	case "reflection":
		j.Reflections++
	case "memory_injected":
		j.MemoryHits += d.Hits
	case "process_eval":
		if d.Verdict != "" {
			j.Verdict = d.Verdict
		}
	}
}

func windowTime(t time.Time) string { return t.UTC().Format(TimeLayout) }

func parseTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, s)
}
