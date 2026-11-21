package project

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tcs76321/athanor/internal/dag"
)

func TestCreateDAGPersistsCycleID(t *testing.T) {
	r, _ := openRepo(t)
	ctx := context.Background()
	p, _, err := r.Create(ctx, "cycles", CapabilityCode, validGoal, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, tasks, err := r.CreateDAG(ctx, p.ID, "Build a small cycle with one task.", []TaskSpec{
		{Key: "a", Title: "A", CycleID: "cycle-1"},
		{Key: "b", Title: "B", DependsOn: []string{"a"}},
	})
	if err != nil {
		t.Fatalf("CreateDAG: %v", err)
	}
	if len(tasks) != 2 || tasks[0].CycleID != "cycle-1" || tasks[1].CycleID != "" {
		t.Fatalf("cycle ids = %q/%q, want cycle-1/empty", tasks[0].CycleID, tasks[1].CycleID)
	}
	loaded, err := r.Task(ctx, tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.CycleID != "cycle-1" {
		t.Errorf("loaded cycle = %q, want cycle-1", loaded.CycleID)
	}
}

func TestCreateDAGPersistsTaskChecks(t *testing.T) {
	r, _ := openRepo(t)
	ctx := context.Background()
	p, _, err := r.Create(ctx, "checks", CapabilityCode, validGoal, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	checks := &ExecutionChecks{RequiredSections: []string{"Verdict"}, MaxWords: 120}
	_, tasks, err := r.CreateDAG(ctx, p.ID, "Build a small cycle with one task.", []TaskSpec{
		{Key: "a", Title: "A", Checks: checks},
	})
	if err != nil {
		t.Fatalf("CreateDAG: %v", err)
	}
	loaded, err := r.Task(ctx, tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Checks == nil || loaded.Checks.MaxWords != 120 || len(loaded.Checks.RequiredSections) != 1 {
		t.Fatalf("loaded checks = %+v, want the declared set", loaded.Checks)
	}
}

func TestCreateDAGPersistsGraph(t *testing.T) {
	r, s := openRepo(t)
	ctx := context.Background()
	p, _, err := r.Create(ctx, "demo", CapabilityCode, validGoal, "", nil)
	if err != nil {
		t.Fatal(err)
	}

	specs := []TaskSpec{
		{Key: "phase", Title: "Phase 1", Description: "group"},
		{Key: "schema", ParentKey: "phase", Title: "Schema", Criteria: []string{"schema.sql exists"},
			Budget: dag.Budget{MaxJobs: 1, MaxLLMCalls: 4, MaxTokens: 8000, MaxWallTime: 20 * time.Minute}},
		{Key: "impl", ParentKey: "phase", Title: "Implement", DependsOn: []string{"schema"}, Criteria: []string{"tests pass"}},
	}
	goalID, tasks, err := r.CreateDAG(ctx, p.ID, "Build a small REST endpoint with tests.", specs)
	if err != nil {
		t.Fatalf("CreateDAG: %v", err)
	}
	if goalID == "" || len(tasks) != 3 {
		t.Fatalf("goalID=%q tasks=%d", goalID, len(tasks))
	}

	var goalStatus string
	if err := s.DB().QueryRow(`SELECT status FROM goals WHERE id = ?`, goalID).Scan(&goalStatus); err != nil {
		t.Fatal(err)
	}
	if goalStatus != "decomposed" {
		t.Errorf("goal status = %q, want decomposed", goalStatus)
	}

	byKey := map[string]Task{}
	for _, task := range tasks {
		if task.GoalID != goalID || task.ProjectID != p.ID || task.Status != "pending" {
			t.Errorf("task %s = %+v", task.Title, task)
		}
		byKey[task.Title] = task
	}
	schema, impl := byKey["Schema"], byKey["Implement"]
	if schema.ParentID == "" || schema.ParentID != byKey["Phase 1"].ID {
		t.Errorf("schema parent = %q, phase id = %q", schema.ParentID, byKey["Phase 1"].ID)
	}
	if len(impl.DependsOn) != 1 || impl.DependsOn[0] != schema.ID {
		t.Errorf("impl deps = %v, schema id = %q", impl.DependsOn, schema.ID)
	}
	if schema.Budget.MaxJobs != 1 || schema.Budget.MaxWallTime != 20*time.Minute {
		t.Errorf("schema budget = %+v", schema.Budget)
	}
}

func TestCreateDAGRejectsBadSpecs(t *testing.T) {
	r, _ := openRepo(t)
	ctx := context.Background()
	p, _, err := r.Create(ctx, "demo", CapabilityText, validGoal, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		specs []TaskSpec
	}{
		{"empty", nil},
		{"duplicate key", []TaskSpec{{Key: "a", Title: "a"}, {Key: "a", Title: "b"}}},
		{"unknown parent", []TaskSpec{{Key: "a", ParentKey: "ghost", Title: "a"}}},
		{"unknown dep", []TaskSpec{{Key: "a", DependsOn: []string{"ghost"}, Title: "a"}}},
		{"empty key", []TaskSpec{{Key: "", Title: "a"}}},
		{"invalid tools", []TaskSpec{{Key: "a", Title: "a", AllowedTools: []string{"shell"}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, _, err := r.CreateDAG(ctx, p.ID, validGoal, c.specs); err == nil {
				t.Fatalf("expected error")
			}
		})
	}
}

func TestCreateDAGMissingProject(t *testing.T) {
	r, _ := openRepo(t)
	_, _, err := r.CreateDAG(context.Background(), "nope", validGoal,
		[]TaskSpec{{Key: "a", Title: "a"}})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestTasksByGoalUnknownIsEmpty(t *testing.T) {
	r, _ := openRepo(t)
	tasks, err := r.TasksByGoal(context.Background(), "nope")
	if err != nil {
		t.Fatalf("TasksByGoal: %v", err)
	}
	if len(tasks) != 0 {
		t.Fatalf("tasks = %v, want none", tasks)
	}
}

// TestRecomputeGoalStatus covers the known-issues B1 goal lifecycle: the goal
// follows its task graph (in flight → completed / failed), and a blocked leaf
// keeps it in flight rather than failing it.
func TestRecomputeGoalStatus(t *testing.T) {
	r, _ := openRepo(t)
	ctx := context.Background()
	p, _, err := r.Create(ctx, "demo", CapabilityCode, validGoal, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	newGoal := func() (string, string) {
		goalID, tasks, err := r.CreateDAG(ctx, p.ID, "Build a small REST endpoint with tests.",
			[]TaskSpec{{Key: "a", Title: "a", Criteria: []string{"x"}}})
		if err != nil {
			t.Fatal(err)
		}
		return goalID, tasks[0].ID
	}
	recompute := func(goalID string) string {
		if err := r.RecomputeGoalStatus(ctx, goalID); err != nil {
			t.Fatal(err)
		}
		got, err := r.GoalStatus(ctx, goalID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	// Pending → running → completed.
	g1, id1 := newGoal()
	set := func(id, to string) {
		if err := r.SetTaskStatus(ctx, id, to); err != nil {
			t.Fatal(err)
		}
	}
	if got := recompute(g1); got != "decomposed" {
		t.Fatalf("pending goal = %q, want decomposed", got)
	}
	set(id1, TaskRunning)
	if got := recompute(g1); got != "decomposed" {
		t.Fatalf("running goal = %q, want decomposed", got)
	}
	set(id1, TaskCompleted)
	if got := recompute(g1); got != "completed" {
		t.Fatalf("completed goal = %q, want completed", got)
	}

	// A blocked leaf is recoverable, so the goal stays in flight.
	g2, id2 := newGoal()
	set(id2, TaskBlocked)
	if got := recompute(g2); got != "decomposed" {
		t.Fatalf("blocked goal = %q, want decomposed", got)
	}

	// A terminal failure with nothing in flight fails the goal.
	set(id2, TaskPending)
	set(id2, TaskRunning)
	set(id2, TaskFailed)
	if got := recompute(g2); got != "failed" {
		t.Fatalf("failed goal = %q, want failed", got)
	}
}
