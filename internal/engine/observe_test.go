package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/notebook"
)

func TestObserveForRepairReadsOneFileIntoNotebook(t *testing.T) {
	e := newEnv(t)
	nb := notebook.New(e.db)
	e.eng.SetNotebook(nb)
	e.ollama.setGeneric(`{"read_file":"repo/main.py"}`)

	projectID, taskID, jobID := e.createProjectTask(t, "code",
		"Fix the failing Python module in the repository.")
	j, _ := e.jobs.Get(context.Background(), jobID)
	p, _ := e.projects.Get(context.Background(), projectID)
	task, _ := e.projects.Task(context.Background(), taskID)

	e.eng.phaseDeps.ObserveForRepair(context.Background(), j, p, task, "main")

	calls := e.runner.Calls()
	found := false
	for _, call := range calls {
		if call.Tool == "ReadFile" && call.Cmd == "repo/main.py" {
			found = true
		}
	}
	if !found {
		t.Fatalf("read_file was not dispatched: %+v", calls)
	}
	entries, err := nb.Recent(context.Background(), jobID, 10)
	if err != nil {
		t.Fatal(err)
	}
	found = false
	for _, entry := range entries {
		if entry.Kind == notebook.KindObservation && strings.Contains(entry.Content, "def add") {
			found = true
		}
	}
	if !found {
		t.Fatalf("observation missing from notebook: %+v", entries)
	}
}

func TestObserveForRepairSearchesRepository(t *testing.T) {
	e := newEnv(t)
	nb := notebook.New(e.db)
	e.eng.SetNotebook(nb)
	e.ollama.setGeneric(`{"search":"needle"}`)
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "app.py"), []byte("first\nneedle here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	projectID, taskID, jobID := e.createProjectTask(t, "code",
		"Fix the failing Python module in the repository.")
	if err := e.projects.SetRepositoryPath(context.Background(), projectID, repo); err != nil {
		t.Fatal(err)
	}
	j, _ := e.jobs.Get(context.Background(), jobID)
	p, _ := e.projects.Get(context.Background(), projectID)
	task, _ := e.projects.Task(context.Background(), taskID)

	e.eng.phaseDeps.ObserveForRepair(context.Background(), j, p, task, "main")
	for _, call := range e.runner.Calls() {
		if call.Tool == "ReadFile" {
			t.Fatalf("search request dispatched a read: %+v", call)
		}
	}
	entries, err := nb.Recent(context.Background(), jobID, 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range entries {
		if entry.Kind == notebook.KindObservation && strings.Contains(entry.Content, "app.py:2") {
			found = true
		}
	}
	if !found {
		t.Fatalf("search observation missing: %+v", entries)
	}
}

func TestObserveForRepairNoFile(t *testing.T) {
	e := newEnv(t)
	nb := notebook.New(e.db)
	e.eng.SetNotebook(nb)
	e.ollama.setGeneric(`{"read_file":null}`)
	projectID, taskID, jobID := e.createProjectTask(t, "code",
		"Fix the failing Python module in the repository.")
	j, _ := e.jobs.Get(context.Background(), jobID)
	p, _ := e.projects.Get(context.Background(), projectID)
	task, _ := e.projects.Task(context.Background(), taskID)

	e.eng.phaseDeps.ObserveForRepair(context.Background(), j, p, task, "main")
	for _, call := range e.runner.Calls() {
		if call.Tool == "ReadFile" {
			t.Fatalf("read_file ran for a null request: %+v", call)
		}
	}
}

func TestObserveForRepairBoundedLoop(t *testing.T) {
	e := newEnv(t)
	nb := notebook.New(e.db)
	e.eng.SetNotebook(nb)
	steps := 3
	e.cfg.Execution.Policy.ObservationSteps = &steps
	e.ollama.setGenericSequence(
		`{"read_file":"repo/a.py"}`,
		`{"read_file":"repo/b.py"}`,
		`{"read_file":null}`,
	)
	projectID, taskID, jobID := e.createProjectTask(t, "code",
		"Fix the failing Python module in the repository.")
	j, _ := e.jobs.Get(context.Background(), jobID)
	p, _ := e.projects.Get(context.Background(), projectID)
	task, _ := e.projects.Task(context.Background(), taskID)

	e.eng.phaseDeps.ObserveForRepair(context.Background(), j, p, task, "main")

	reads := 0
	for _, call := range e.runner.Calls() {
		if call.Tool == "ReadFile" {
			reads++
		}
	}
	if reads != 2 {
		t.Fatalf("read_file calls = %d, want 2", reads)
	}
	entries, err := nb.Recent(context.Background(), jobID, 10)
	if err != nil {
		t.Fatal(err)
	}
	observations := 0
	for _, entry := range entries {
		if entry.Kind == notebook.KindObservation {
			observations++
		}
	}
	if observations != 2 {
		t.Fatalf("observations = %d, want 2: %+v", observations, entries)
	}
}

func TestObserveForRepairReusesCompletedReadStep(t *testing.T) {
	e := newEnv(t)
	nb := notebook.New(e.db)
	e.eng.SetNotebook(nb)
	steps := 2
	e.cfg.Execution.Policy.ObservationSteps = &steps
	projectID, taskID, jobID := e.createProjectTask(t, "code",
		"Fix the failing Python module in the repository.")
	j, _ := e.jobs.Get(context.Background(), jobID)
	p, _ := e.projects.Get(context.Background(), projectID)
	task, _ := e.projects.Task(context.Background(), taskID)

	e.ollama.setGenericSequence(`{"read_file":"repo/a.py"}`, `{"read_file":null}`)
	e.eng.phaseDeps.ObserveForRepair(context.Background(), j, p, task, "main")
	before := readsOf(e)
	if before != 1 {
		t.Fatalf("first read count = %d, want 1", before)
	}

	e.ollama.setGenericSequence(`{"read_file":"repo/a.py"}`, `{"read_file":null}`)
	e.eng.phaseDeps.ObserveForRepair(context.Background(), j, p, task, "main")
	if after := readsOf(e); after != before {
		t.Fatalf("read_file repeated despite a completed step: %d -> %d", before, after)
	}
}

func readsOf(e *testEnv) int {
	n := 0
	for _, call := range e.runner.Calls() {
		if call.Tool == "ReadFile" {
			n++
		}
	}
	return n
}
