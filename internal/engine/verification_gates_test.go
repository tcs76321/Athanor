// F5 acceptance-gate tests (ADR-0058): require_tests_for_code and
// require_documentation_for_code are real, decisive gates, not dormant
// config. The default engine test env disables them (see newEnvWithCfg); these
// tests turn them on.
package engine

import (
	"context"
	"testing"

	"github.com/tcs76321/athanor/internal/config"
	"github.com/tcs76321/athanor/internal/engine/phases"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/toolenvelope"
)

// gateConfig returns a default config with both code gates set explicitly.
func gateConfig(t *testing.T, tests, docs bool) *config.Config {
	t.Helper()
	cfg, err := config.Default()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Execution.RequireTestsForCode = &tests
	cfg.Execution.RequireDocumentationForCode = &docs
	return cfg
}

// gateEngine builds a bare engine with the phase dependencies wired for the
// verifyCandidate gate tests. The verification path needs only cfg and a
// runtime; no repositories are touched when no test command runs.
func gateEngine(cfg *config.Config) *Engine {
	e := &Engine{cfg: cfg}
	e.phaseDeps = &phases.Deps{Cfg: cfg}
	return e
}

// TestVerifyCandidate_RequireTestsWiring proves the engine resolves
// execution.require_tests_for_code into the verifier input: with no runner,
// a code candidate is a hard failure when the gate is on and non-decisive
// when it is off.
func TestVerifyCandidate_RequireTestsWiring(t *testing.T) {
	ctx := context.Background()
	p := project.Project{Capabilities: []string{project.CapabilityCode}}

	on := gateEngine(gateConfig(t, true, false))
	res, _, err := on.phaseDeps.VerifyCandidate(ctx, job.Job{}, p, project.Task{}, "print(1)", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !res.HardDecisive() || res.HardPassed {
		t.Errorf("tests required, none ran: got %+v, want hard failure", res)
	}

	off := gateEngine(gateConfig(t, false, false))
	res, _, err = off.phaseDeps.VerifyCandidate(ctx, job.Job{}, p, project.Task{}, "print(1)", 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.HardDecisive() {
		t.Errorf("tests not required: got %+v, want non-decisive", res)
	}
}

// TestVerifyCandidate_RequireDocsWiring proves the docs gate is decisive only
// when required and that a documented candidate passes it.
func TestVerifyCandidate_RequireDocsWiring(t *testing.T) {
	ctx := context.Background()
	p := project.Project{Capabilities: []string{project.CapabilityCode}}

	on := gateEngine(gateConfig(t, false, true))
	res, _, err := on.phaseDeps.VerifyCandidate(ctx, job.Job{}, p, project.Task{}, "print(1)", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !res.HardDecisive() || res.HardPassed {
		t.Errorf("docs required, none present: got %+v, want hard failure", res)
	}

	documented := "def add(a, b):\n    \"\"\"Return the sum of a and b.\"\"\"\n    return a + b\n"
	res, _, err = on.phaseDeps.VerifyCandidate(ctx, job.Job{}, p, project.Task{}, documented, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !res.HardDecisive() || !res.HardPassed {
		t.Errorf("docs required, present: got %+v, want hard pass", res)
	}
	if res.AcceptDecisive() {
		t.Errorf("docs-only pass must not be acceptance-decisive: %+v", res)
	}

	// A code candidate with no test command and only a docstring must fall to
	// the judge, not be accepted on documentation presence.
	noRunner := &Engine{cfg: gateConfig(t, false, true)}
	noRunner.phaseDeps = &phases.Deps{Cfg: noRunner.cfg}
	res, _, err = noRunner.phaseDeps.VerifyCandidate(ctx, job.Job{},
		project.Project{Capabilities: []string{project.CapabilityCode}},
		project.Task{}, documented, 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.AcceptDecisive() {
		t.Errorf("code with no test command accepted on docs alone: %+v", res)
	}

	off := gateEngine(gateConfig(t, false, false))
	res, _, err = off.phaseDeps.VerifyCandidate(ctx, job.Job{}, p, project.Task{}, "print(1)", 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.HardDecisive() {
		t.Errorf("docs not required: got %+v, want non-decisive", res)
	}
}

// TestCodeJob_HardPassIsNotVetoedByJudgeMissingCriteria pins the P0 fix: a
// passing test run decides acceptance; the judge may add advisory
// missing_criteria/security_issues but cannot reject the candidate on prose
// alone.
func TestCodeJob_HardPassIsNotVetoedByJudgeMissingCriteria(t *testing.T) {
	zero := 0
	e := newEnvWithCfg(t, func(c *config.Config) {
		off := false
		c.Execution.RequireTestsForCode = &off
		c.Execution.RequireDocumentationForCode = &off
		c.Execution.MaxReflectionLoops = &zero
	})
	for i := 0; i < 8; i++ {
		e.ollama.evalVerdicts = append(e.ollama.evalVerdicts,
			`{"passed":false,"score":0.2,"failed_tests":[],"missing_criteria":["judge says style is weak"],"security_issues":["judge says it looks unsafe"],"style_issues":[],"better_than_previous":false,"confidence":0.9,"summary":"tests pass but the judge dislikes it"}`)
	}
	e.runner.WithExit(0)

	jobID := e.submitCode(t)
	e.eng.Run(context.Background(), jobID)

	j, err := e.jobs.Get(context.Background(), jobID)
	if err != nil {
		t.Fatal(err)
	}
	if j.State != job.StateCompleted {
		t.Fatalf("state = %s, want completed (hard test pass must decide acceptance)", j.State)
	}
}

// TestCodeJob_FailsWhenGatesUnsatisfied is the end-to-end proof: a code job
// with the tests gate on and no runner cannot be accepted, and exhausts
// reflection into `failed`.
func TestCodeJob_FailsWhenGatesUnsatisfied(t *testing.T) {
	zero := 0
	e := newEnvWithCfg(t, func(c *config.Config) {
		on := true
		c.Execution.RequireTestsForCode = &on
		c.Execution.RequireDocumentationForCode = &on
		c.Execution.MaxReflectionLoops = &zero
	})
	// No runner: verifyCandidate's tests gate is decisive-fail for every
	// candidate.
	e.eng.runner = nil

	jobID := e.submitCode(t)
	e.eng.Run(context.Background(), jobID)

	j, err := e.jobs.Get(context.Background(), jobID)
	if err != nil {
		t.Fatal(err)
	}
	if j.State != job.StateFailed {
		t.Fatalf("state = %s, want failed (code gates unsatisfied)", j.State)
	}
}

// TestCodeJob_NoTestRunWhenExecuteCodeDisallowed proves a soft-skipped
// execute_code never falls through to testing a pristine work tree. The
// candidate was not staged, so tests must not run; the require_tests gate then
// rejects the candidate deterministically.
func TestCodeJob_NoTestRunWhenExecuteCodeDisallowed(t *testing.T) {
	zero := 0
	e := newEnvWithCfg(t, func(c *config.Config) {
		on := true
		c.Execution.RequireTestsForCode = &on
		c.Execution.RequireDocumentationForCode = &on
		c.Execution.MaxReflectionLoops = &zero
	})
	e.runner.WithDisallow(toolenvelope.ToolExecuteCode).WithExit(0)

	jobID := e.submitCode(t)
	e.eng.Run(context.Background(), jobID)

	for _, call := range e.runner.Calls() {
		if call.Tool == "RunTests" {
			t.Fatalf("RunTests ran without a staged candidate: %+v", call)
		}
	}
	j, err := e.jobs.Get(context.Background(), jobID)
	if err != nil {
		t.Fatal(err)
	}
	if j.State != job.StateFailed {
		t.Fatalf("state = %s, want failed (tests never ran, so the gate fails)", j.State)
	}
}

// TestCodeJob_CompletesWhenGatesSatisfied is the positive control: with both
// gates on, a job whose candidates carry tests (fake exit 0) and docs is
// accepted normally.
func TestCodeJob_CompletesWhenGatesSatisfied(t *testing.T) {
	e := newEnvWithCfg(t, func(c *config.Config) {
		on := true
		c.Execution.RequireTestsForCode = &on
		c.Execution.RequireDocumentationForCode = &on
	})
	e.ollama.setGeneric("def add(a, b):\n    \"\"\"Return the sum of a and b.\"\"\"\n    return a + b\n")

	jobID := e.submitCode(t)
	e.eng.Run(context.Background(), jobID)

	j, err := e.jobs.Get(context.Background(), jobID)
	if err != nil {
		t.Fatal(err)
	}
	if j.State != job.StateCompleted {
		t.Fatalf("state = %s, want completed (gates satisfied)", j.State)
	}
}
