package engine

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/tcs76321/athanor/internal/job"
)

// Run drives one job from its current state to a terminal state (or
// paused). Safe to call on an already-terminal or already-running job.
func (e *Engine) Run(ctx context.Context, jobID string) {
	e.mu.Lock()
	if e.running[jobID] {
		e.mu.Unlock()
		return // another goroutine owns this job
	}
	e.running[jobID] = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.running, jobID)
		e.mu.Unlock()
		// A pause request that raced a naturally completed phase must not
		// poison a later user cancel.
		e.clearPauseRequested(jobID)
	}()
	// A panic in a phase is contained to this job. Without this, a nil map,
	// a bad index, or a parser panic in any phase would kill the daemon —
	// the opposite of the §23 endurance posture. The handler commits the
	// failure, records a correction, and tears the pod down; the process
	// keeps running and the job is diagnosable from the event log.
	defer func() {
		if r := recover(); r != nil {
			e.handleJobPanic(jobID, r)
		}
	}()

	for {
		j, err := e.jobs.Get(ctx, jobID)
		if err != nil {
			slog.Error("engine: loading job", "job", jobID, "err", err)
			return
		}
		if j.State.Terminal() {
			e.FinalizeTerminal(ctx, jobID)
			return
		}
		if j.State == job.StatePaused || j.State == job.StateAwaitingApproval {
			// A parked job is resumable, not running. Its Job Pod must not
			// stay resident while it waits for a human, a power event, or a
			// budget window; resume re-stages it.
			e.stopPod(ctx, jobID)
			return
		}

		// ADR-0091: a direct Run (Recover, tests) may not have gone through
		// Enqueue's admission. Reserve before the first phase; a deferred job
		// stays queued.
		if j.State == job.StateQueued {
			if ok, _ := e.admitHorizon(ctx, jobID); !ok {
				return
			}
		}

		// §22.1 / §24: the kill switch or the power policy can stop work.
		// Active jobs pause (and are re-driven by Recover or ResumePaused);
		// queued jobs simply stay queued (nothing has started).
		if reason := e.pauseReason(); reason != "" {
			if job.CanTransition(j.State, job.StatePaused) {
				if _, err := e.jobs.Transition(ctx, jobID, job.StatePaused); err != nil {
					slog.Error("engine: pausing", "job", jobID, "reason", reason, "err", err)
				} else {
					e.audit(ctx, jobID, map[string]any{
						"event": "job_paused", "reason": reason, "from": string(j.State),
					})
				}
			}
			e.stopPod(ctx, jobID)
			return
		}

		// M6-T10 (§13.3): capture the strategy profile once, at start.
		if j.State == job.StateQueued {
			e.captureProfile(ctx, j)
		}

		if err := e.step(ctx, j); err != nil {
			if errors.Is(err, ErrPaused) {
				e.stopPod(ctx, jobID)
				return
			}
			// An external state write can land while a phase is running:
			// the UI's pause control, a HITL resume, or a concurrent cancel.
			// The phase's next transition then fails its compare-and-swap or
			// the paused-resume invariant. Re-read before treating the error
			// as a job failure — the job is not broken, it was moved. Without
			// this, pausing a running job from the UI reliably failed it.
			if cur, gerr := e.jobs.Get(ctx, jobID); gerr == nil {
				switch {
				case cur.State == job.StatePaused || cur.State == job.StateAwaitingApproval:
					e.audit(ctx, jobID, map[string]any{
						"event": "phase_aborted_by_external_state",
						"phase": string(j.State), "to": string(cur.State),
						"error": err.Error(),
					})
					e.stopPod(ctx, jobID)
					return
				case cur.State.Terminal():
					e.FinalizeTerminal(ctx, jobID)
					return
				}
			}
			// An operator stop or a temporary hold cancels the phase and parks
			// the job in `paused`; it is resumable, not cancelled.
			if errors.Is(err, context.Canceled) && e.wasPauseRequested(jobID) {
				cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
				cur, gerr := e.jobs.Get(cctx, jobID)
				if gerr == nil && job.CanTransition(cur.State, job.StatePaused) {
					if _, terr := e.jobs.Transition(cctx, jobID, job.StatePaused); terr == nil {
						e.audit(cctx, jobID, map[string]any{
							"event": "job_paused", "reason": "operator", "from": string(cur.State),
						})
					}
				}
				e.stopPod(cctx, jobID)
				e.clearPauseRequested(jobID)
				cancel()
				return
			}
			// A user Cancel is a terminal `cancelled`, not a failure. The
			// phase context is already canceled, so commit on a detached,
			// bounded context; the pod teardown follows below.
			if errors.Is(err, context.Canceled) && e.wasUserCancelled(jobID) {
				cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
				if _, terr := e.jobs.Transition(cctx, jobID, job.StateCancelled); terr != nil {
					slog.Error("engine: marking job cancelled", "job", jobID, "err", terr)
				} else {
					e.audit(cctx, jobID, map[string]any{
						"event": "job_cancelled", "state": string(j.State),
					})
					e.FinalizeTerminal(cctx, jobID)
				}
				cancel()
				return
			}
			slog.Error("engine: phase failed", "job", jobID, "state", j.State, "err", err)
			if _, terr := e.jobs.Transition(ctx, jobID, job.StateFailed); terr != nil {
				slog.Error("engine: marking job failed", "job", jobID, "err", terr)
			} else {
				// M6-T6 records the failure as a CorrectionRecord (§18.1).
				e.recordFailureCorrection(ctx, jobID, j.ProjectID, j.State, err)
				// One terminal path owns outcome/process capture, scratch
				// cleanup, budget settlement, scheduler notification, and pod
				// teardown. A failure is terminal too.
				e.FinalizeTerminal(ctx, jobID)
			}
			e.audit(ctx, jobID, map[string]any{
				"event": "job_failed", "state": string(j.State), "error": err.Error(),
			})
			return
		}
		// A successful step is a successful resume (§8.3: the recovery
		// flag clears once the job makes progress again). M3-T4 commit
		// 4.1 moved the reflection counter to `system_state`, so
		// `RecoveryFlag` is now solely the engine's "interrupted
		// after a crash" annotation; clearing it is unconditional.
		if j.RecoveryFlag != "" {
			if err := e.jobs.SetRecoveryFlag(ctx, jobID, ""); err != nil {
				slog.Warn("engine: clearing recovery flag", "job", jobID, "err", err)
			}
		}
	}
}
