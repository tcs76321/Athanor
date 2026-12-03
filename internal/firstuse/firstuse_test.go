package firstuse

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/tcs76321/athanor/internal/contract"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/migrations"
)

type fakeEnqueuer struct{ ids []string }

func (f *fakeEnqueuer) Enqueue(id string) { f.ids = append(f.ids, id) }

type fakeContracts struct {
	calls int
	c     contract.Contract
}

func (f *fakeContracts) Create(_ context.Context, c contract.Contract) (contract.Contract, error) {
	f.calls++
	c.ID = "contract-1"
	c.Hash = "sha256:draft"
	f.c = c
	return c, nil
}

type fakeIndexer struct {
	calls int
	sum   Summary
	err   error
}

func (f *fakeIndexer) IndexOnceSummary(context.Context, string, string) (Summary, error) {
	f.calls++
	return f.sum, f.err
}

type frozen bool

func (f frozen) Frozen() bool { return bool(f) }

func newDeps(t *testing.T, idx Indexer, freezer Freezer) (Deps, *fakeEnqueuer) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := store.Migrate(st.DB(), migrations.FS, ""); err != nil {
		t.Fatal(err)
	}
	eng := &fakeEnqueuer{}
	return Deps{
		Projects: project.NewRepo(st), Jobs: job.NewRepository(st),
		Engine: eng, Indexer: idx, Events: st, Freezer: freezer,
	}, eng
}

func TestCreateRunsPreindexThenStartsTheJob(t *testing.T) {
	idx := &fakeIndexer{sum: Summary{Indexed: 2, Chunks: 5, Summarized: 2}}
	deps, eng := newDeps(t, idx, frozen(false))
	res, err := Create(context.Background(), deps, Input{
		Name: "demo", Capability: "code", Goal: "Write a small parser.",
		RepositoryPath: t.TempDir(), Start: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Project.ID == "" || res.Task.ID == "" || res.JobID == "" {
		t.Fatalf("result = %+v, want project/task/job", res)
	}
	if idx.calls != 1 || res.Index == nil || res.Index.Chunks != 5 {
		t.Errorf("pre-index = %d / %+v, want one pass with chunks=5", idx.calls, res.Index)
	}
	if len(eng.ids) != 1 || eng.ids[0] != res.JobID {
		t.Errorf("enqueued = %v, want %s", eng.ids, res.JobID)
	}
	task, err := deps.Projects.Task(context.Background(), res.Task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != project.TaskRunning {
		t.Errorf("task status = %q, want %q: a started job must not leave the task pending", task.Status, project.TaskRunning)
	}
}

func TestGuidedCreateDraftsAContract(t *testing.T) {
	deps, _ := newDeps(t, nil, frozen(false))
	fake := &fakeContracts{}
	deps.Contracts = fake
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "pyproject.toml"), []byte("[tool.pytest.ini_options]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Create(context.Background(), deps, Input{
		Goal: "Build a small parser with tests.", RepositoryPath: repo, Start: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if fake.calls != 1 || res.ContractID != "contract-1" {
		t.Fatalf("contract = calls=%d id=%q", fake.calls, res.ContractID)
	}
	if fake.c.ProjectID != res.Project.ID || fake.c.Workspace.Path != repo {
		t.Fatalf("draft = %+v", fake.c)
	}
	if fake.c.Workspace.TestCommand != "pytest -q" {
		t.Fatalf("test command = %q", fake.c.Workspace.TestCommand)
	}
	if len(fake.c.RequiredScopes()) < 2 {
		t.Fatalf("draft has no approval scopes: %+v", fake.c.RequiredScopes())
	}
}

func TestStartTaskJobRefusesWhenFrozen(t *testing.T) {
	deps, eng := newDeps(t, nil, frozen(true))
	ctx := context.Background()
	p, task, err := deps.Projects.Create(ctx, "frozen", project.CapabilityText, "Write a short brief.", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := StartTaskJob(ctx, deps.Events, deps.Projects, deps.Jobs, deps.Engine, frozen(true), task.ID, p.ID); !errors.Is(err, ErrFrozen) {
		t.Fatalf("StartTaskJob = %v, want ErrFrozen", err)
	}
	jobs, err := deps.Jobs.ByTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 0 || len(eng.ids) != 0 {
		t.Fatalf("frozen start created work: jobs=%v enqueued=%v", jobs, eng.ids)
	}
}

func TestStartTaskJobRequiresContractApproval(t *testing.T) {
	deps, eng := newDeps(t, nil, frozen(false))
	ctx := context.Background()
	p, task, err := deps.Projects.Create(ctx, "contracted", project.CapabilityCode,
		"Build a small parser with tests.", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	contracts := contract.NewStore(deps.Events)
	c, err := contracts.Create(ctx, contract.Contract{
		ProjectID: p.ID, TaskID: task.ID,
		Goal: "Build a small parser with tests.",
		Workspace: contract.Workspace{
			Mode: contract.ModeExisting, Path: t.TempDir(),
			Language: "python", TestCommand: "pytest -q",
		},
		Deliverables: []contract.Deliverable{{Path: "src/", Kind: "code"}},
		Network:      contract.Network{Hosts: []contract.Host{{Host: "docs.python.org", Methods: []string{"GET"}}}},
		Commands:     []contract.Command{{Argv: []string{"pytest", "-q"}}},
		Acceptance:   []string{"pytest exits 0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := StartTaskJob(ctx, deps.Events, deps.Projects, deps.Jobs, deps.Engine, frozen(false), task.ID, p.ID); err == nil {
		t.Fatal("unapproved contract started a job")
	} else {
		var approval *ContractApprovalError
		if !errors.As(err, &approval) || len(approval.Pending) == 0 {
			t.Fatalf("error = %v, want ContractApprovalError", err)
		}
	}
	if jobs, _ := deps.Jobs.ByTask(ctx, task.ID); len(jobs) != 0 || len(eng.ids) != 0 {
		t.Fatalf("unapproved contract created work: jobs=%v enqueued=%v", jobs, eng.ids)
	}
	for _, scope := range c.RequiredScopes() {
		if _, err := contracts.Approve(ctx, c.ID, scope, "reviewed"); err != nil {
			t.Fatal(err)
		}
	}
	jobID, err := StartTaskJob(ctx, deps.Events, deps.Projects, deps.Jobs, deps.Engine, frozen(false), task.ID, p.ID)
	if err != nil || jobID == "" {
		t.Fatalf("approved contract did not start: job=%q err=%v", jobID, err)
	}
	if len(eng.ids) != 1 || eng.ids[0] != jobID {
		t.Fatalf("enqueued = %v, want %s", eng.ids, jobID)
	}
}

// TestCreateInfersCapabilities proves the no-archetype product path: the
// project's capability set and first task kind come from the goal, not a form
// field (ADR-0093).
func TestCreateInfersCapabilities(t *testing.T) {
	deps, _ := newDeps(t, nil, frozen(false))
	res, err := Create(context.Background(), deps, Input{
		Name: "inferred", Goal: "Implement a small parser and write the README documentation.",
		Start: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(res.Project.Capabilities, project.CapabilityCode) ||
		!slices.Contains(res.Project.Capabilities, project.CapabilityDocument) {
		t.Errorf("capabilities = %v, want code+document", res.Project.Capabilities)
	}
	if res.Task.ID != "" {
		t.Errorf("guided create made placeholder task %q; the plan owns the first task", res.Task.ID)
	}
}

func TestCreateMetadataOnlySkipsIndexAndJob(t *testing.T) {
	idx := &fakeIndexer{}
	deps, eng := newDeps(t, idx, frozen(false))
	res, err := Create(context.Background(), deps, Input{
		Name: "meta", Capability: "text", Goal: "Write a short note about this project.",
		RepositoryPath: t.TempDir(), Start: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.JobID != "" || len(eng.ids) != 0 || idx.calls != 0 {
		t.Errorf("metadata create started work: job=%q enq=%v index=%d", res.JobID, eng.ids, idx.calls)
	}
}

func TestCreateRefusesWhenFrozen(t *testing.T) {
	deps, _ := newDeps(t, nil, frozen(true))
	_, err := Create(context.Background(), deps, Input{Name: "frozen", Capability: "text", Goal: "Do work.", Start: true})
	if !errors.Is(err, ErrFrozen) {
		t.Fatalf("err = %v, want ErrFrozen", err)
	}
}

func TestGuidedCreateHasNoPlaceholderTask(t *testing.T) {
	deps, eng := newDeps(t, nil, frozen(false))
	res, err := Create(context.Background(), deps, Input{
		Name: "guided", Goal: "Write a short project brief.", Start: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Task.ID != "" || res.JobID != "" || len(eng.ids) != 0 {
		t.Fatalf("guided create made work: task=%q job=%q enqueued=%v", res.Task.ID, res.JobID, eng.ids)
	}
	tasks, err := deps.Projects.TasksByProject(context.Background(), res.Project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 0 {
		t.Fatalf("guided create left %d placeholder tasks, want 0", len(tasks))
	}
}

func TestDirectCreateStartsOneJob(t *testing.T) {
	deps, eng := newDeps(t, nil, frozen(false))
	res, err := Create(context.Background(), deps, Input{
		Name: "direct", Goal: "Write a short project brief.", Start: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Task.ID == "" || res.JobID == "" || len(eng.ids) != 1 || eng.ids[0] != res.JobID {
		t.Fatalf("direct create = task %q job %q enqueued %v, want one job", res.Task.ID, res.JobID, eng.ids)
	}
}

func TestCreateDegradesOnIndexFailure(t *testing.T) {
	idx := &fakeIndexer{err: errors.New("index unavailable")}
	deps, eng := newDeps(t, idx, frozen(false))
	res, err := Create(context.Background(), deps, Input{
		Name: "degraded", Capability: "code", Goal: "Write a small parser for this format.",
		RepositoryPath: t.TempDir(), Start: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.IndexWarning == "" || res.JobID == "" || len(eng.ids) != 1 {
		t.Errorf("degraded create = %+v / enq %v, want a warning and a started job", res, eng.ids)
	}
}

func TestCreateRejectsMissingRepositoryPath(t *testing.T) {
	deps, _ := newDeps(t, nil, frozen(false))
	if _, err := Create(context.Background(), deps, Input{
		Name: "missing", Capability: "code", Goal: "Write a small parser.",
		RepositoryPath: filepath.Join(t.TempDir(), "does-not-exist"),
	}); err == nil {
		t.Fatal("a nonexistent repository path was accepted")
	}
}
