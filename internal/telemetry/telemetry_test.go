package telemetry

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/migrations"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "athanor.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := store.Migrate(st.DB(), migrations.FS, ""); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return st
}

func TestSummarize(t *testing.T) {
	since := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	until := since.Add(24 * time.Hour)
	rows := []JobCost{
		{
			JobID: "j1", State: "completed", Result: "accepted_new",
			PromptTokens: 1000, CompletionTokens: 500, ReasoningTokens: 100, Tokens: 1500,
			WallMS: 60000, Score: 0.8, Verdict: "escalation rescued the job",
			Phases: map[string]PhaseCost{
				"diverging":  {Calls: 2, PromptTokens: 800, CompletionTokens: 400, Tokens: 1200},
				"evaluating": {Calls: 1, PromptTokens: 200, CompletionTokens: 100, Tokens: 300},
			},
			Models: map[string]ModelCost{
				"m1": {Calls: 3, Tokens: 1500},
			},
		},
		{
			JobID: "j2", State: "completed", Result: "accepted_previous",
			PromptTokens: 300, CompletionTokens: 200, Tokens: 500, WallMS: 30000,
			Phases: map[string]PhaseCost{"planning": {Calls: 1, PromptTokens: 300, CompletionTokens: 200, Tokens: 500}},
			Models: map[string]ModelCost{"m2": {Calls: 1, Tokens: 500}},
		},
		{JobID: "j3", State: "failed", Result: "failed"},
	}
	r := Summarize(since, until, rows)
	if r.Jobs != 3 || r.Completed != 2 || r.AcceptedNew != 1 || r.AcceptedPrevious != 1 || r.Failed != 1 {
		t.Fatalf("counts = %+v", r)
	}
	if r.Tokens != 2000 || r.PromptTokens != 1300 || r.CompletionTokens != 700 || r.ReasoningTokens != 100 {
		t.Fatalf("tokens = %+v", r)
	}
	if r.WallMS != 90000 {
		t.Fatalf("wall = %d, want 90000", r.WallMS)
	}
	if !closeTo(r.TokensPerAccepted, 2000) {
		t.Errorf("tokens per accepted = %v, want 2000", r.TokensPerAccepted)
	}
	if !closeTo(r.AcceptedPer1MTokens, 500) {
		t.Errorf("accepted per 1M tokens = %v, want 500", r.AcceptedPer1MTokens)
	}
	if !closeTo(r.QualityPer1MTokens, 0.8/2000*1_000_000) {
		t.Errorf("quality per 1M tokens = %v", r.QualityPer1MTokens)
	}
	if !closeTo(r.AvgAcceptedScore, 0.8) {
		t.Errorf("avg accepted score = %v, want 0.8", r.AvgAcceptedScore)
	}
	if r.Phases["diverging"].Tokens != 1200 || r.Phases["planning"].Calls != 1 {
		t.Errorf("phases = %+v", r.Phases)
	}
	if r.Models["m1"].Calls != 3 || r.Models["m2"].Tokens != 500 {
		t.Errorf("models = %+v", r.Models)
	}
	if r.Verdicts["escalation rescued the job"] != 1 {
		t.Errorf("verdicts = %+v", r.Verdicts)
	}
}

func TestSummarizeEmptyDenominatorsAreZero(t *testing.T) {
	r := Summarize(time.Time{}, time.Time{}, nil)
	if r.TokensPerAccepted != 0 || r.AcceptedPer1MTokens != 0 || r.QualityPer1MTokens != 0 {
		t.Fatalf("empty ratios = %+v, want zeros", r)
	}
}

func TestBuildAggregatesTerminalJob(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := st.DB().ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO projects (id, name, goal) VALUES ('p1','proj','build things that last')`)
	exec(`INSERT INTO tasks (id, project_id, title, status) VALUES ('t1','p1','do work','completed')`)
	exec(`INSERT INTO jobs (id, task_id, project_id, state) VALUES ('j1','t1','p1','completed')`)
	for _, d := range []map[string]any{
		{"event": "llm_call", "phase": "planning", "model": "m1", "prompt_tokens": 100, "completion_tokens": 50, "reasoning_tokens": 10},
		{"event": "llm_call", "phase": "diverging", "model": "m1", "prompt_tokens": 200, "completion_tokens": 80},
		{"event": "divergence_start", "candidates": 2},
		{"event": "self_refine"},
		{"event": "reflection"},
		{"event": "memory_injected", "hits": 3},
		{"event": "process_eval", "verdict": "escalation rescued the job"},
	} {
		if _, err := st.AppendEvent(ctx, store.Event{Category: "jobs", JobID: "j1", ProjectID: "p1", Data: d}); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO artifacts (id, project_id, job_id, kind, status) VALUES ('a1','p1','j1','code','accepted')`)

	r, err := Build(ctx, st, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if r.Jobs != 1 || r.Completed != 1 || r.AcceptedNew != 1 {
		t.Fatalf("counts = %+v", r)
	}
	if r.Tokens != 430 || r.PromptTokens != 300 || r.CompletionTokens != 130 || r.ReasoningTokens != 10 {
		t.Fatalf("tokens = %+v", r)
	}
	if r.Rows[0].Result != "accepted_new" {
		t.Fatalf("result = %q, want accepted_new", r.Rows[0].Result)
	}
	if r.Rows[0].Cycles != 1 || r.Rows[0].Candidates != 2 || r.Rows[0].Repairs != 1 || r.Rows[0].Reflections != 1 || r.Rows[0].MemoryHits != 3 {
		t.Fatalf("mechanisms = %+v", r.Rows[0])
	}
	if r.Rows[0].Verdict != "escalation rescued the job" {
		t.Fatalf("verdict = %q", r.Rows[0].Verdict)
	}
	if r.Phases["planning"].Calls != 1 || r.Phases["diverging"].Calls != 1 {
		t.Fatalf("phases = %+v", r.Phases)
	}
	if r.Models["m1"].Calls != 2 || r.Models["m1"].Tokens != 430 {
		t.Fatalf("models = %+v", r.Models)
	}
}

func TestBuildIgnoresNonTerminalJobs(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := st.DB().ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO projects (id, name, goal) VALUES ('p1','proj','build things that last')`)
	exec(`INSERT INTO tasks (id, project_id, title, status) VALUES ('t1','p1','do work','running')`)
	exec(`INSERT INTO jobs (id, task_id, project_id, state) VALUES ('j1','t1','p1','diverging')`)
	if _, err := st.AppendEvent(ctx, store.Event{Category: "jobs", JobID: "j1", ProjectID: "p1",
		Data: map[string]any{"event": "llm_call", "prompt_tokens": 100}}); err != nil {
		t.Fatal(err)
	}

	r, err := Build(ctx, st, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if r.Jobs != 0 || r.Tokens != 0 {
		t.Fatalf("report = %+v, want empty", r)
	}
}

func closeTo(got, want float64) bool {
	return math.Abs(got-want) < 1e-9
}
