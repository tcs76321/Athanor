package engine

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/tcs76321/athanor/internal/job"
)

// SetOnJobTerminal wires the terminal-transition observer the M6-T2
// scheduler uses to advance a decomposed task graph (ADR-0033). It fires
// once per terminal transition from Run (both the normal terminal branch
// and the phase-error path). A nil fn (the default) is a no-op.
func (e *Engine) SetOnJobTerminal(fn func(ctx context.Context, jobID string, state job.State)) {
	e.onTerminal = fn
}

// signalTerminal invokes the terminal observer, if any. The callback runs
// on the engine's job goroutine; the scheduler serializes its own work.
func (e *Engine) signalTerminal(ctx context.Context, jobID string, state job.State) {
	if e.onTerminal != nil {
		e.onTerminal(ctx, jobID, state)
	}
}

// staticCap is the fallback ConcurrencyCap when no PowerManager is
// FinalizeTerminal runs the one-time teardown for any terminal job. It is the
// public seam external writers (HITL rejection/expiry, the UI) use after they
// commit a terminal transition; it is idempotent enough to run more than once.
func (e *Engine) FinalizeTerminal(ctx context.Context, jobID string) {
	j, err := e.jobs.Get(ctx, jobID)
	if err != nil {
		slog.Error("engine: loading terminal job", "job", jobID, "err", err)
		return
	}
	if !j.State.Terminal() {
		return
	}
	e.finalizeTerminal(ctx, jobID, j)
}

// finalizeTerminal performs the one-time teardown for a job that has reached a
// terminal state. Order matters: captureOutcome reads the per-job reflection
// counter from system_state, so scratch must not be cleared until after the
// outcome is written.
func (e *Engine) finalizeTerminal(ctx context.Context, jobID string, j job.Job) {
	// ADR-0114: leave a bounded deterministic summary for later projects/jobs.
	e.rememberCompletedJob(ctx, j)
	// ADR-0119: evaluate the trajectory itself, not only the final artifact.
	e.evaluateProcess(ctx, j)
	// M6-T10 (§13.3): capture the immutable outcome before any teardown that
	// can block and before the scratch clear removes the reflection counter.
	e.captureOutcome(ctx, jobID)
	// Learning substrate: snapshot the job after the strategy outcome exists,
	// so candidates/operations/cost are all available in one record.
	e.captureExperience(ctx, jobID)
	// M5-T5 (ADR-0023 §5): a finished job's evictions are history, not state.
	// Clearing here (and only here) keeps `system_state` bounded while a
	// paused job keeps its suppression for the resume.
	e.state.Clear(ctx, jobID)
	// ADR-0091: close the horizon grant with actual spend before any teardown
	// that can block.
	e.settleHorizon(ctx, jobID)
	// ADR-0141: a completed retain block records what the cycle covered so
	// the next run can suppress repeats. It must run before teardown so a
	// crash still leaves the ledger write idempotent on retry.
	e.recordCoverage(ctx, j)
	// M6-T2 (ADR-0033): let the scheduler advance the graph.
	e.signalTerminal(ctx, jobID, j.State)
	// M2-T4b.5 (ADR-0024 §2): a terminal job's Job Pod has no further use;
	// stop it (idempotent, nil-safe).
	e.stopPod(ctx, jobID)
	// The per-job generator family is only needed for the verifier cast.
	e.castMu.Lock()
	delete(e.jobFamily, jobID)
	e.castMu.Unlock()
}

// handleJobPanic contains a panic from one job's goroutine. It records the
// panic and the phase it happened in, fails the job if it is still active,
// captures the runtime-error correction, and stops the job's pod. The daemon
// itself keeps running: a single bad phase must not take down work that is
// already in flight or queued.
//
// The context is detached from the (possibly canceled) phase context so the
// post-mortem rows are still written, and bounded so a wedged database cannot
// hold the goroutine indefinitely. A second panic in this handler is logged
// by the deferred guard rather than escaping.
func (e *Engine) handleJobPanic(jobID string, recovered any) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	stack := debug.Stack()
	if len(stack) > 8<<10 {
		stack = stack[:8<<10]
	}
	slog.Error("engine: job panicked",
		"job", jobID, "panic", fmt.Sprint(recovered), "stack", string(stack))

	defer func() {
		if r := recover(); r != nil {
			slog.Error("engine: panic handler itself failed", "job", jobID, "panic", fmt.Sprint(r))
		}
	}()

	j, err := e.jobs.Get(ctx, jobID)
	if err != nil {
		slog.Error("engine: loading panicked job", "job", jobID, "err", err)
		e.stopPod(ctx, jobID)
		return
	}
	e.audit(ctx, jobID, map[string]any{
		"event": "job_panicked", "phase": string(j.State), "panic": fmt.Sprint(recovered),
	})
	if !j.State.Terminal() {
		if _, terr := e.jobs.Transition(ctx, jobID, job.StateFailed); terr != nil {
			slog.Error("engine: failing panicked job", "job", jobID, "err", terr)
		} else {
			e.recordFailureCorrection(ctx, jobID, j.ProjectID, j.State,
				fmt.Errorf("panic: %v", recovered))
			e.FinalizeTerminal(ctx, jobID)
		}
	} else {
		e.FinalizeTerminal(ctx, jobID)
	}
	e.stopPod(ctx, jobID)
}
