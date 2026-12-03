package firstuse

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/architect"
	"github.com/tcs76321/athanor/internal/cycle"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/workflow"
)

type fakeStarter struct {
	goalID string
	jobs   []string
	err    error
}

func (f *fakeStarter) Start(_ context.Context, goalID string) ([]string, error) {
	f.goalID = goalID
	return f.jobs, f.err
}

func buildFrame(t *testing.T) architect.Frame {
	t.Helper()
	return architect.Frame{
		Name: "Ledger CLI", Goal: "Build a ledger CLI with tests.",
		Repository: t.TempDir(), Capabilities: []string{"code"},
		FirstCycle: "build", ReviewPolicy: "external actions need approval",
	}
}

func buildGraph() workflow.Graph {
	return workflow.Graph{
		Blocks: []workflow.Block{
			{ID: "implement", Kind: workflow.KindImplement},
			{ID: "test", Kind: workflow.KindTest},
		},
		Edges: []workflow.Edge{{From: "implement", To: "test"}},
	}
}

func TestCreateDraftThenStart(t *testing.T) {
	deps, _ := newDeps(t, &fakeIndexer{sum: Summary{Chunks: 2}}, frozen(false))
	cycles := cycle.NewRepo(deps.Events)
	draft, err := CreateDraft(context.Background(), deps, cycles, ApproveInput{
		Frame: buildFrame(t), Graph: buildGraph(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if draft.Cycle.State != cycle.StateDraft {
		t.Errorf("state = %q, want draft", draft.Cycle.State)
	}
	var tasks int
	if err := deps.Events.DB().QueryRow(`SELECT COUNT(*) FROM tasks WHERE project_id = ?`, draft.Project.ID).Scan(&tasks); err != nil {
		t.Fatal(err)
	}
	if tasks != 0 {
		t.Errorf("tasks = %d before start, want 0", tasks)
	}
	starter := &fakeStarter{jobs: []string{"job-1"}}
	res, err := StartDraft(context.Background(), deps, cycles, starter, draft.Cycle.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Cycle.State != cycle.StateRunning || len(res.Tasks) != 2 || len(res.JobIDs) != 1 {
		t.Errorf("started = %+v", res)
	}
}

func TestStartDraftRefusesWhenFrozen(t *testing.T) {
	deps, _ := newDeps(t, &fakeIndexer{}, frozen(false))
	cycles := cycle.NewRepo(deps.Events)
	draft, err := CreateDraft(context.Background(), deps, cycles, ApproveInput{
		Frame: buildFrame(t), Graph: buildGraph(),
	})
	if err != nil {
		t.Fatal(err)
	}
	deps.Freezer = frozen(true)
	starter := &fakeStarter{jobs: []string{"job-1"}}
	if _, err := StartDraft(context.Background(), deps, cycles, starter, draft.Cycle.ID); !errors.Is(err, ErrFrozen) {
		t.Fatalf("StartDraft = %v, want ErrFrozen", err)
	}
	if starter.goalID != "" {
		t.Fatalf("frozen cycle started: goal=%q", starter.goalID)
	}
	var tasks int
	if err := deps.Events.DB().QueryRow(`SELECT COUNT(*) FROM tasks WHERE project_id = ?`, draft.Project.ID).Scan(&tasks); err != nil {
		t.Fatal(err)
	}
	if tasks != 0 {
		t.Fatalf("frozen start created %d tasks", tasks)
	}
}

func TestStartDraftRejectsInvalidEditedGraph(t *testing.T) {
	deps, _ := newDeps(t, &fakeIndexer{}, frozen(false))
	cycles := cycle.NewRepo(deps.Events)
	draft, err := CreateDraft(context.Background(), deps, cycles, ApproveInput{
		Frame: buildFrame(t), Graph: buildGraph(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := cycles.SetGraph(context.Background(), draft.Cycle.ID, `{"blocks":[{"id":"a","kind":"teleport"}]}`); err != nil {
		t.Fatal(err)
	}
	if _, err := StartDraft(context.Background(), deps, cycles, nil, draft.Cycle.ID); err == nil {
		t.Fatal("invalid edited graph started")
	}
	got, err := cycles.Get(context.Background(), draft.Cycle.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != cycle.StateDraft {
		t.Errorf("state = %q, want draft", got.State)
	}
}

func TestStartTemplateCreatesAndStartsCycle(t *testing.T) {
	deps, _ := newDeps(t, &fakeIndexer{}, frozen(false))
	cycles := cycle.NewRepo(deps.Events)
	ctx := context.Background()
	p, err := deps.Projects.CreateGuided(ctx, project.Intent{
		Name: "briefs", Goal: "Write a daily brief.", Sources: []string{"https://example.com/a"},
	})
	if err != nil {
		t.Fatal(err)
	}
	starter := &fakeStarter{jobs: []string{"job-1"}}
	res, err := StartTemplate(ctx, deps, cycles, starter, p, workflow.DailyBriefTemplate(), "trig-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Cycle.Kind != cycle.KindOperate || res.Cycle.State != cycle.StateRunning {
		t.Errorf("cycle = %+v", res.Cycle)
	}
	if res.Cycle.TemplateID != "daily-brief" || res.Cycle.TemplateVersion != 1 || res.Cycle.TriggerID != "trig-1" {
		t.Errorf("provenance = %+v", res.Cycle)
	}
	if len(res.Tasks) != len(workflow.DailyBriefTemplate().Graph.Blocks) {
		t.Errorf("tasks = %d", len(res.Tasks))
	}
	for _, task := range res.Tasks {
		if task.CycleID != res.Cycle.ID {
			t.Errorf("task %s cycle = %q", task.ID, task.CycleID)
		}
	}
	if starter.goalID != res.GoalID || len(res.JobIDs) != 1 {
		t.Errorf("started = %+v", res)
	}
}

func TestStartTemplateInjectsLocalSources(t *testing.T) {
	deps, _ := newDeps(t, &fakeIndexer{}, frozen(false))
	cycles := cycle.NewRepo(deps.Events)
	ctx := context.Background()
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "sources"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "sources", "note.md"), []byte("The authoritative fact."), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := deps.Projects.CreateGuided(ctx, project.Intent{
		Name: "briefs", Goal: "Write a cited brief.", RepositoryPath: repo,
		Sources: []string{"note.md"},
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := StartTemplate(ctx, deps, cycles, &fakeStarter{jobs: []string{"job-1"}}, p, workflow.DailyBriefTemplate(), "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, task := range res.Tasks {
		if strings.Contains(task.Description, "SOURCE MATERIAL") && strings.Contains(task.Description, "The authoritative fact.") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no task carried the source text: %+v", res.Tasks)
	}
}

func TestApproveCycleCreatesProjectCycleAndDAG(t *testing.T) {
	idx := &fakeIndexer{sum: Summary{Indexed: 2, Chunks: 4}}
	deps, _ := newDeps(t, idx, frozen(false))
	cycles := cycle.NewRepo(deps.Events)
	starter := &fakeStarter{jobs: []string{"job-1"}}

	res, err := ApproveCycle(context.Background(), deps, cycles, starter, ApproveInput{
		Frame: buildFrame(t), Graph: buildGraph(),
	})
	if err != nil {
		t.Fatalf("ApproveCycle: %v", err)
	}
	if res.Project.ID == "" || res.Cycle.ID == "" || res.GoalID == "" {
		t.Fatalf("ids = %+v", res)
	}
	if res.Cycle.Ordinal != 0 || res.Cycle.Kind != cycle.KindBuild || res.Cycle.State != cycle.StateRunning {
		t.Errorf("cycle = %+v", res.Cycle)
	}
	if len(res.Tasks) != 2 {
		t.Fatalf("tasks = %d, want 2", len(res.Tasks))
	}
	for _, task := range res.Tasks {
		if task.CycleID != res.Cycle.ID {
			t.Errorf("task %s cycle = %q, want %q", task.ID, task.CycleID, res.Cycle.ID)
		}
	}
	if starter.goalID != res.GoalID || len(res.JobIDs) != 1 || res.JobIDs[0] != "job-1" {
		t.Errorf("starter goal/jobs = %q/%v", starter.goalID, res.JobIDs)
	}
	if idx.calls != 1 || res.Index == nil || res.Index.Chunks != 4 {
		t.Errorf("index = %+v calls=%d", res.Index, idx.calls)
	}
}

func TestApproveCycleWithoutStarterLeavesApproved(t *testing.T) {
	deps, _ := newDeps(t, &fakeIndexer{}, frozen(false))
	cycles := cycle.NewRepo(deps.Events)
	res, err := ApproveCycle(context.Background(), deps, cycles, nil, ApproveInput{
		Frame: buildFrame(t), Graph: buildGraph(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Cycle.State != cycle.StateApproved {
		t.Errorf("state = %q, want approved", res.Cycle.State)
	}
	if len(res.JobIDs) != 0 {
		t.Errorf("jobs = %v", res.JobIDs)
	}
}

func TestApproveCycleRejectsInvalidGraphBeforeCreate(t *testing.T) {
	deps, _ := newDeps(t, &fakeIndexer{}, frozen(false))
	cycles := cycle.NewRepo(deps.Events)
	_, err := ApproveCycle(context.Background(), deps, cycles, nil, ApproveInput{
		Frame: buildFrame(t),
		Graph: workflow.Graph{Blocks: []workflow.Block{{ID: "a", Kind: "teleport"}}},
	})
	if err == nil {
		t.Fatal("invalid graph accepted")
	}
	var n int
	if qerr := deps.Events.DB().QueryRow(`SELECT COUNT(*) FROM projects`).Scan(&n); qerr != nil {
		t.Fatal(qerr)
	}
	if n != 0 {
		t.Errorf("projects = %d after invalid graph, want 0", n)
	}
}

func TestApproveCycleRefusesWhenFrozen(t *testing.T) {
	deps, _ := newDeps(t, &fakeIndexer{}, frozen(true))
	cycles := cycle.NewRepo(deps.Events)
	_, err := ApproveCycle(context.Background(), deps, cycles, nil, ApproveInput{
		Frame: buildFrame(t), Graph: buildGraph(),
	})
	if !errors.Is(err, ErrFrozen) {
		t.Fatalf("err = %v, want ErrFrozen", err)
	}
}

func TestApproveCycleStarterFailureKeepsCycleApproved(t *testing.T) {
	deps, _ := newDeps(t, &fakeIndexer{}, frozen(false))
	cycles := cycle.NewRepo(deps.Events)
	starter := &fakeStarter{err: errors.New("scheduler down")}
	res, err := ApproveCycle(context.Background(), deps, cycles, starter, ApproveInput{
		Frame: buildFrame(t), Graph: buildGraph(),
	})
	if err == nil {
		t.Fatal("starter failure was swallowed")
	}
	got, gerr := cycles.Get(context.Background(), res.Cycle.ID)
	if gerr != nil {
		t.Fatal(gerr)
	}
	if got.State != cycle.StateApproved {
		t.Errorf("state = %q, want approved", got.State)
	}
}
