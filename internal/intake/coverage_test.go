package intake

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/dag"
	"github.com/tcs76321/athanor/internal/discovery"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/planning"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/migrations"
)

func openIntake(t *testing.T) (*Service, *project.Repo, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := store.Migrate(st.DB(), migrations.FS, ""); err != nil {
		t.Fatal(err)
	}
	repo := project.NewRepo(st)
	return New(Deps{Projects: repo, Jobs: job.NewRepository(st), Events: st}), repo, st
}

func TestBuildDeterministicPlanVariants(t *testing.T) {
	cases := []struct {
		name string
		p    project.Project
		o    discovery.Option
		want string
	}{
		{"text", project.Project{Name: "Brief", Goal: "Write a brief.", Capabilities: []string{project.CapabilityText}},
			discovery.Option{Title: "Brief", Outcome: "A brief", Method: "Write it", Check: "It is short"},
			"A baseline note"},
		{"code", project.Project{Name: "Fix", Goal: "Fix the bug.", Capabilities: []string{project.CapabilityCode}, RepositoryPath: "/repo"},
			discovery.Option{Title: "Fix", Outcome: "A fix", Method: "Patch it", Check: "Tests pass"},
			"Inspect the code"},
		{"data", project.Project{Name: "Data", Goal: "Normalize the CSV.", Capabilities: []string{project.CapabilityData}},
			discovery.Option{Title: "Data", Outcome: "A table", Method: "Normalize", Check: "Schema passes"},
			"source inventory"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc, specs := BuildDeterministicPlan(c.p, c.o)
			if len(specs) != 3 {
				t.Fatalf("specs = %d, want 3", len(specs))
			}
			if !strings.Contains(doc, c.o.Outcome) {
				t.Fatalf("plan document does not carry the outcome: %q", doc)
			}
			joined := specs[0].Title + " " + specs[0].Criteria[0] + " " + specs[0].Description
			if !strings.Contains(joined, c.want) {
				t.Fatalf("baseline does not mention %q: %+v", c.want, specs[0])
			}
			if specs[1].DependsOn[0] != "baseline" || specs[2].DependsOn[0] != "deliverable" {
				t.Fatalf("plan is not dependency-ordered: %+v", specs)
			}
		})
	}

	p := project.Project{Name: "Sources", Goal: "Summarize.", Capabilities: []string{project.CapabilityDocument},
		Boundaries: "Do not browse", Sources: []string{"https://example.com/a"}}
	o := discovery.Option{Title: "Sources", Outcome: "A summary", Method: "Read", Check: "Every claim cites a source", Scope: "Only the source"}
	doc, specs := BuildDeterministicPlan(p, o)
	for _, want := range []string{"## Limits", "Do not browse"} {
		if !strings.Contains(doc, want) {
			t.Errorf("plan document missing %q", want)
		}
	}
	if !strings.Contains(specs[1].Description, "https://example.com/a") {
		t.Errorf("deliverable does not carry the allowed source: %q", specs[1].Description)
	}
	if len(specs[1].Criteria) == 0 || !strings.Contains(specs[1].Criteria[0], "Every claim cites a source") {
		t.Errorf("check did not become the deliverable criterion: %+v", specs[1].Criteria)
	}
}

func TestValidateGraphAndCapabilitySet(t *testing.T) {
	_, specs := BuildDeterministicPlan(project.Project{Name: "P", Goal: "Write.", Capabilities: []string{project.CapabilityText}},
		discovery.Option{Title: "P", Outcome: "Out", Method: "M", Check: "C"})
	if err := ValidateGraph(specs, dag.Limits{MaxTasks: 10, MaxDepth: 5, MaxTotalJobs: 20}); err != nil {
		t.Fatalf("deterministic plan rejected: %v", err)
	}
	bad := append([]project.TaskSpec(nil), specs...)
	bad[1].Key = bad[0].Key
	if err := ValidateGraph(bad, dag.Limits{MaxTasks: 10, MaxDepth: 5, MaxTotalJobs: 20}); err == nil {
		t.Fatal("duplicate key was accepted")
	}
	if err := ValidateGraph(nil, dag.Limits{MaxTasks: 10, MaxDepth: 5}); err == nil {
		t.Fatal("empty graph was accepted")
	}

	got := capabilitySet(project.Project{Capabilities: []string{project.CapabilityText}}, specs)
	if len(got) < 2 || got[0] != project.CapabilityText {
		t.Fatalf("capability set = %v", got)
	}
}

func TestSourceAccessAndToolAppend(t *testing.T) {
	code := withSourceAccess(project.CapabilityCode, []string{"read_file"})
	if !contains(code, "fetch_url") || !contains(code, "execute_code") {
		t.Fatalf("code tools = %v", code)
	}
	text := withSourceAccess(project.CapabilityText, nil)
	if len(text) != 1 || text[0] != "fetch_url" {
		t.Fatalf("text tools = %v", text)
	}
	if got := appendTool([]string{"a"}, "a"); len(got) != 1 {
		t.Fatalf("appendTool duplicated: %v", got)
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func TestChooseCandidate(t *testing.T) {
	sess := planning.Session{
		SelectedIndex: 1,
		Candidates: []planning.Candidate{
			{ID: "a", Status: "ready"},
			{ID: "b", Status: "ready"},
		},
	}
	if c, ok := chooseCandidate(sess, "a"); !ok || c.ID != "a" {
		t.Fatalf("explicit choice = %+v, %v", c, ok)
	}
	if c, ok := chooseCandidate(sess, "missing"); ok {
		t.Fatalf("missing candidate selected: %+v", c)
	}
	if c, ok := chooseCandidate(sess, ""); !ok || c.ID != "b" {
		t.Fatalf("selected index = %+v, %v", c, ok)
	}
	one := planning.Session{Candidates: []planning.Candidate{{ID: "only"}}}
	if c, ok := chooseCandidate(one, ""); !ok || c.ID != "only" {
		t.Fatalf("single candidate = %+v, %v", c, ok)
	}
	if _, ok := chooseCandidate(planning.Session{}, ""); ok {
		t.Fatal("empty session chose a candidate")
	}
}

func TestStateAndRunLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, repo, _ := openIntake(t)
	p, err := repo.CreateGuided(ctx, project.Intent{
		Goal: "Build a small add function with tests.", OnRamp: project.OnRampDirect,
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := svc.State(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Stage != StagePlan {
		t.Fatalf("direct stage = %q, want plan", st.Stage)
	}

	// Approving the deterministic plan creates tasks; the stage becomes working.
	if _, err := svc.Approve(ctx, p.ID, "deterministic"); err != nil {
		t.Fatal(err)
	}
	st, err = svc.State(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Stage != StageWorking {
		t.Fatalf("approved stage = %q, want working", st.Stage)
	}

	svc.runs["p"] = &Run{Status: statusRunning}
	svc.reportRun("p", discovery.ProgressEvent{Stage: "prompt", Detail: "asking", Bytes: 12})
	svc.reportRun("p", discovery.ProgressEvent{Stage: "prompt", Detail: "asking", Bytes: 12})
	run := svc.RunFor("p")
	if run == nil || run.Stage != "prompt" || run.PromptBytes != 12 {
		t.Fatalf("run = %+v", run)
	}
	if len(run.Steps) != 1 {
		t.Fatalf("duplicate step was recorded: %+v", run.Steps)
	}
	svc.finishRun("p", "discovery", 3, nil)
	if got := svc.RunFor("p"); got.Status != statusDone || got.Options != 3 {
		t.Fatalf("finished run = %+v", got)
	}
	svc.Cancel("p") // no cancel func: must not panic
	svc.plans["p"] = &Run{Status: statusRunning}
	svc.reportPlan("p", planning.ProgressEvent{Stage: "seed", Detail: "expanding", Candidates: 2})
	svc.finishPlanRun("p", 2, context.Canceled)
	if got := svc.PlanRunFor("p"); got.Status != statusFailed || !strings.Contains(got.Detail, "cancelled") {
		t.Fatalf("cancelled plan run = %+v", got)
	}
	if got := svc.RunFor("missing"); got != nil {
		t.Fatalf("missing run = %+v", got)
	}
}

func TestNilSeamsReturnErrors(t *testing.T) {
	svc := New(Deps{})
	ctx := context.Background()
	if err := svc.StartDirections(ctx, "p"); err == nil {
		t.Fatal("StartDirections without discovery succeeded")
	}
	if err := svc.StartPlans(ctx, "p", ""); err == nil {
		t.Fatal("StartPlans without planning succeeded")
	}
	if err := svc.SelectDirection(ctx, "p", "o"); err == nil {
		t.Fatal("SelectDirection without discovery succeeded")
	}
	if err := svc.SelectPlan(ctx, "p", "c"); err == nil {
		t.Fatal("SelectPlan without planning succeeded")
	}
	svc.audit(ctx, "p", "event", nil) // nil Events must be safe
}
