package jobstate

import (
	"context"
	"encoding/json"
	"testing"
)

func TestBeginFinishStepReusesResult(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	const job = "job-1"
	key := StepKey("git", "artifact-1")

	step, err := s.BeginStep(ctx, job, "comparing", "git_commit", key, "args")
	if err != nil {
		t.Fatal(err)
	}
	if step.State != StepRunning || step.Attempts != 1 {
		t.Fatalf("begin = %+v", step)
	}
	if err := s.FinishStep(ctx, job, key, map[string]any{"commit": "abc123"}); err != nil {
		t.Fatal(err)
	}
	done, err := s.GetStep(ctx, job, key)
	if err != nil {
		t.Fatal(err)
	}
	if done.State != StepDone || done.Attempts != 1 {
		t.Fatalf("done = %+v", done)
	}
	var result map[string]string
	if err := json.Unmarshal(done.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result["commit"] != "abc123" {
		t.Fatalf("result = %+v", result)
	}

	again, err := s.BeginStep(ctx, job, "comparing", "git_commit", key, "args")
	if err != nil {
		t.Fatal(err)
	}
	if again.State != StepDone || again.Attempts != 2 {
		t.Fatalf("reopen done = %+v", again)
	}
	if err := s.FinishStep(ctx, job, key, map[string]any{"commit": "other"}); err != nil {
		t.Fatal(err)
	}
	still, err := s.GetStep(ctx, job, key)
	if err != nil {
		t.Fatal(err)
	}
	if string(still.Result) != string(done.Result) {
		t.Fatalf("finished step was rewritten: %s", still.Result)
	}
}

func TestFailStepIsRetryable(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	const job = "job-1"
	key := StepKey("tool", "run_tests")

	step, err := s.BeginStep(ctx, job, "evaluating", "run_tests", key, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FailStep(ctx, job, key, "exit 1"); err != nil {
		t.Fatal(err)
	}
	failed, err := s.GetStep(ctx, job, key)
	if err != nil {
		t.Fatal(err)
	}
	if failed.State != StepFailed || failed.Error != "exit 1" {
		t.Fatalf("failed = %+v", failed)
	}
	if step.State == failed.State {
		t.Fatal("step state did not change")
	}
	retry, err := s.BeginStep(ctx, job, "evaluating", "run_tests", key, "")
	if err != nil {
		t.Fatal(err)
	}
	if retry.State != StepRunning || retry.Attempts != 2 {
		t.Fatalf("retry = %+v", retry)
	}
}

func TestRecoverStepsMarksRunningUncertain(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	const job = "job-1"
	key := StepKey("tool", "execute_code")
	if _, err := s.BeginStep(ctx, job, "evaluating", "execute_code", key, ""); err != nil {
		t.Fatal(err)
	}
	n, err := s.RecoverSteps(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("recovered = %d, want 1", n)
	}
	step, err := s.GetStep(ctx, job, key)
	if err != nil {
		t.Fatal(err)
	}
	if step.State != StepUncertain {
		t.Fatalf("state = %s, want uncertain", step.State)
	}
	// A resumed phase may retry; the attempt counter keeps the audit.
	if _, err := s.BeginStep(ctx, job, "evaluating", "execute_code", key, ""); err != nil {
		t.Fatal(err)
	}
	step, _ = s.GetStep(ctx, job, key)
	if step.State != StepRunning || step.Attempts != 2 {
		t.Fatalf("retry = %+v", step)
	}
}

func TestStepKeyIsStableAndSeparated(t *testing.T) {
	a := StepKey("ab", "c")
	b := StepKey("a", "bc")
	if a == b {
		t.Fatal("NUL separator did not separate parts")
	}
	if a != StepKey("ab", "c") {
		t.Fatal("StepKey is not deterministic")
	}
	if len(a) != 32 {
		t.Fatalf("key length = %d", len(a))
	}
}

func TestStepsForJob(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	const job = "job-1"
	for _, action := range []string{"one", "two"} {
		if _, err := s.BeginStep(ctx, job, "diverging", action, StepKey(action), ""); err != nil {
			t.Fatal(err)
		}
	}
	steps, err := s.StepsForJob(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 {
		t.Fatalf("steps = %d, want 2", len(steps))
	}
}
