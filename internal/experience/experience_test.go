package experience

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tcs76321/athanor/internal/artifact"
	"github.com/tcs76321/athanor/internal/evaluation"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/internal/strategy"
	"github.com/tcs76321/athanor/migrations"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "experience.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := store.Migrate(s.DB(), migrations.FS, ""); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRecordCapturesJobExperience(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	projects := project.NewRepo(st)
	p, task, err := projects.Create(ctx, "demo", project.CapabilityCode,
		"Build a small REST endpoint with tests and documentation.", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	repoDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(repoDir, "pyproject.toml"), []byte("[tool.pytest.ini_options]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := projects.SetRepositoryPath(ctx, p.ID, repoDir); err != nil {
		t.Fatal(err)
	}
	jobs := job.NewRepository(st)
	j, err := jobs.Create(ctx, task.ID, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := jobs.Transition(ctx, j.ID, job.StateContextBuilding); err != nil {
		t.Fatal(err)
	}

	strat := strategy.NewRepo(st)
	if _, err := strat.CreateProfile(ctx, strategy.Profile{
		JobID: j.ID, ProjectID: p.ID, Archetype: project.CapabilityCode,
		Signature: []strategy.SignatureEntry{{Phase: "diverging", Persona: "main"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := strat.CreateOutcome(ctx, strategy.Outcome{
		JobID: j.ID, Result: strategy.ResultAcceptedNew, Score: 0.8,
		Candidates: 3, ReflectionLoops: 1, Refines: 2, TokenCost: 1200,
		WallTime: 45 * time.Second, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	art, err := artifact.NewStore(st, t.TempDir()).CreateDraftFor(ctx, p.ID, task.ID, j.ID, artifact.KindCode, []byte("print('ok')\n"))
	if err != nil {
		t.Fatal(err)
	}
	evals := evaluation.NewRepo(st)
	rec := evaluation.NewRecord(j.ID, art.ID)
	rec.PassedTests = true
	rec.Score = 0.9
	if _, err := evals.Create(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, store.Event{
		Category: "jobs", JobID: j.ID,
		Data: map[string]any{"event": "substate_entered", "substate": "running_tests"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, store.Event{
		Category: "jobs", JobID: j.ID,
		Data: map[string]any{"event": "self_refine", "iter": 1},
	}); err != nil {
		t.Fatal(err)
	}

	repo := NewRepo(st)
	got, err := repo.Record(ctx, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Capability != project.CapabilityCode || got.Language != project.LanguagePython {
		t.Fatalf("shape = %+v", got)
	}
	if got.Outcome != strategy.ResultAcceptedNew || !got.Accepted {
		t.Fatalf("outcome = %+v", got)
	}
	if !got.TestsRan || !got.TestsPassed {
		t.Fatalf("tests = ran %v passed %v", got.TestsRan, got.TestsPassed)
	}
	if got.Candidates != 3 || got.ReflectionLoops != 1 || got.Repairs != 3 {
		t.Fatalf("counts = %+v", got)
	}
	if got.Tokens != 1200 || got.WallMS != 45000 {
		t.Fatalf("cost = %+v", got)
	}
	if len(got.ModelRoles) != 1 || got.ModelRoles[0] != "main" {
		t.Fatalf("roles = %v", got.ModelRoles)
	}

	again, err := repo.Record(ctx, j.ID)
	if err != nil || again.ID != got.ID {
		t.Fatalf("idempotent record = %+v err=%v", again, err)
	}
	list, err := repo.List(ctx, p.ID, 10)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v err=%v", list, err)
	}
}

func TestRecordSurvivesMissingOutcome(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	projects := project.NewRepo(st)
	p, task, err := projects.Create(ctx, "demo", project.CapabilityText, "Write a short brief.", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	j, err := job.NewRepository(st).Create(ctx, task.ID, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := NewRepo(st).Record(ctx, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != string(job.StateQueued) || got.Accepted {
		t.Fatalf("fallback = %+v", got)
	}
}
