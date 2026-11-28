package engine

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/tcs76321/athanor/internal/engine/queue"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/store"
)

// staticCap is the fallback ConcurrencyCap when no PowerManager is
// wired. It returns a fixed value derived from cfg.Limits at construction.
type staticCap struct{ max int }

func (s staticCap) MaxConcurrentJobs() int {
	if s.max < 1 {
		return 1
	}
	return s.max
}

// openFreezer is the fallback Freezer when none is wired: the engine is
// never frozen. Production always wires *control.KillSwitch (see New).
type openFreezer struct{}

func (openFreezer) Frozen() bool { return false }

// Enqueue starts asynchronous execution of a job. Returns immediately;
// callers watch progress through the job state and event log. The
// concurrency cap is read at enqueue time, not at construction, so
// profile changes take effect immediately. We block on a goroutine-local
// ticker until the in-flight count drops below the live cap, then run.
//
// Concurrency reservation is atomic: a single CAS increments
// `inFlight` only when the current value is below the live cap, so two
// goroutines polling the same `cap` cannot both pass the
// `< cap` check and then both increment — the second CAS sees the
// first increment and retries. A non-atomic
// `LoadInt64 → AddInt64` here lets the cap be silently exceeded
// under contention, which is exactly what the §24 throttle promises
// it will not do.
func (e *Engine) Enqueue(jobID string) {
	e.EnqueueContext(context.Background(), jobID)
}

// EnqueueContext is Enqueue with a caller-owned lifetime. Cancelling ctx while
// the job is waiting for a slot abandons the wait cleanly; cancelling it while
// the job is running cancels the phase context (use Cancel to mark the job
// cancelled rather than failed).
func (e *Engine) EnqueueContext(ctx context.Context, jobID string) {
	go func() {
		// A stopped Athanor accepts no new work. The job stays queued, and
		// ResumeAll re-enqueues it once the household mode allows work again.
		if e.operatorGate != nil && !e.operatorGate.Allowed() {
			return
		}
		jobCtx, cancel := context.WithCancel(ctx)
		e.cancelMu.Lock()
		e.cancels[jobID] = cancel
		e.cancelMu.Unlock()
		defer func() {
			cancel()
			e.cancelMu.Lock()
			delete(e.cancels, jobID)
			delete(e.cancelled, jobID)
			e.cancelMu.Unlock()
		}()
		// ADR-0091: reserve the horizon grant before competing for a slot, so
		// a deferred job waits without holding the single execution slot.
		if j, err := e.jobs.Get(jobCtx, jobID); err == nil && j.State == job.StateQueued {
			for {
				ok, wait := e.admitHorizon(jobCtx, jobID)
				if ok {
					break
				}
				timer := time.NewTimer(wait)
				select {
				case <-jobCtx.Done():
					timer.Stop()
					e.finishQueuedCancel(jobID)
					return
				case <-timer.C:
				}
			}
		}
		// The job is ready for a slot: register its project priority before
		// competing. The gate only orders waiters; it never blocks a job that
		// is not registered.
		rank, projectID := e.jobPriority(jobCtx, jobID)
		e.priority.Add(jobID, projectID, rank, time.Now())
		defer e.priority.Remove(jobID)
		// ADR-0125: when a lane admission is wired, it owns the slot. A
		// policy refusal falls back to the aggregate cap rather than
		// stranding the job; a canceled wait abandons it.
		if e.admission != nil {
			for {
				max := e.cap.MaxConcurrentJobs()
				if max < 1 {
					max = 1
				}
				if e.priority.Allows(jobID, max, time.Now(), queue.Aging) {
					break
				}
				timer := time.NewTimer(50 * time.Millisecond)
				select {
				case <-jobCtx.Done():
					timer.Stop()
					e.finishQueuedCancel(jobID)
					return
				case <-timer.C:
				}
			}
			lane := e.laneFor(jobCtx, jobID)
			release, aerr := e.admission.Acquire(jobCtx, lane)
			if aerr == nil {
				e.priority.Remove(jobID)
				defer release()
				e.Run(jobCtx, jobID)
				return
			}
			if jobCtx.Err() != nil {
				e.finishQueuedCancel(jobID)
				return
			}
			if !isAdmissionDenied(aerr) {
				slog.Error("engine: lane admission failed", "job", jobID, "lane", lane, "err", aerr)
				return
			}
			slog.Warn("engine: lane admission unavailable; using the aggregate cap", "job", jobID, "lane", lane, "err", aerr)
		}
		for {
			if jobCtx.Err() != nil {
				e.finishQueuedCancel(jobID)
				return
			}
			max := e.cap.MaxConcurrentJobs()
			if max < 1 {
				max = 1
			}
			// Try to reserve a slot with a single CAS. If the cap is
			// exceeded, wait cancellably; if the CAS lost a race, retry
			// immediately so we do not burn a wait cycle.
			cur := atomic.LoadInt64(&e.inFlight)
			if cur >= int64(max) || !e.priority.Allows(jobID, max-int(cur), time.Now(), queue.Aging) {
				timer := time.NewTimer(50 * time.Millisecond)
				select {
				case <-jobCtx.Done():
					timer.Stop()
					e.finishQueuedCancel(jobID)
					return
				case <-timer.C:
				}
				continue
			}
			if !atomic.CompareAndSwapInt64(&e.inFlight, cur, cur+1) {
				continue
			}
			// The slot is reserved: only now is this goroutine allowed to
			// release it. A deferred decrement at goroutine entry would
			// decrement a slot that was never acquired whenever the wait was
			// abandoned, driving inFlight negative and silently raising the
			// cap for the rest of the process lifetime.
			e.priority.Remove(jobID)
			defer atomic.AddInt64(&e.inFlight, -1)
			e.Run(jobCtx, jobID)
			return
		}
	}()
}

// jobPriority reads the project priority for a queued job. The queue uses it
// only for ordering; a lookup failure falls back to medium.
func (e *Engine) jobPriority(ctx context.Context, jobID string) (int, string) {
	j, err := e.jobs.Get(ctx, jobID)
	if err != nil {
		return queue.Rank(project.PriorityMedium), ""
	}
	p, err := e.projects.Get(ctx, j.ProjectID)
	if err != nil {
		return queue.Rank(project.PriorityMedium), j.ProjectID
	}
	return queue.Rank(p.Priority), p.ID
}

// finishQueuedCancel commits `cancelled` for a job that was cancelled while it
// was still waiting for a slot. Cancel marks the user-cancel set before it
// cancels the context, so a caller-owned context cancellation (not a user
// cancel) leaves the job queued for a later Enqueue instead of cancelling it.
func (e *Engine) finishQueuedCancel(jobID string) {
	if !e.wasUserCancelled(jobID) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	j, err := e.jobs.Get(ctx, jobID)
	if err != nil || j.State != job.StateQueued {
		return
	}
	if _, err := e.jobs.Transition(ctx, jobID, job.StateCancelled); err != nil {
		slog.Error("engine: cancelling queued job", "job", jobID, "err", err)
		return
	}
	e.audit(ctx, jobID, map[string]any{
		"event": "job_cancelled", "state": string(j.State), "reason": "queued",
	})
	e.FinalizeTerminal(ctx, jobID)
}

// Cancel asks a job to stop. A job with a live goroutine is marked and its
// context cancelled, so Run commits `cancelled` and finalizes it. A job with
// no goroutine — paused, awaiting approval, or still queued — is cancelled
// directly and finalized here; otherwise those states could not be cancelled
// from the operator surface at all.
func (e *Engine) Cancel(jobID string) bool {
	e.cancelMu.Lock()
	cancel := e.cancels[jobID]
	if cancel != nil {
		e.cancelled[jobID] = true
		e.cancelMu.Unlock()
		cancel()
		return true
	}
	e.cancelMu.Unlock()

	ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	j, err := e.jobs.Get(ctx, jobID)
	if err != nil || j.State.Terminal() {
		return false
	}
	if !job.CanTransition(j.State, job.StateCancelled) {
		return false
	}
	if _, err := e.jobs.Transition(ctx, jobID, job.StateCancelled); err != nil {
		slog.Error("engine: cancelling parked job", "job", jobID, "state", j.State, "err", err)
		return false
	}
	e.audit(ctx, jobID, map[string]any{
		"event": "job_cancelled", "state": string(j.State), "reason": "operator",
	})
	e.FinalizeTerminal(ctx, jobID)
	return true
}

// wasUserCancelled reports whether Cancel marked this job.
func (e *Engine) wasUserCancelled(jobID string) bool {
	e.cancelMu.Lock()
	defer e.cancelMu.Unlock()
	return e.cancelled[jobID]
}

// Pause asks a running job to stop at the phase boundary without becoming
// terminal. It is used by the operator Stopped mode and by "use this
// computer": the phase context is cancelled, Run commits `paused` with the
// current state as paused_from, and a later ResumeAll re-drives it.
func (e *Engine) Pause(jobID string) bool {
	e.cancelMu.Lock()
	cancel := e.cancels[jobID]
	if cancel == nil {
		e.cancelMu.Unlock()
		return false
	}
	e.pauseReq[jobID] = true
	e.cancelMu.Unlock()
	cancel()
	return true
}

// wasPauseRequested reports whether Pause was used for this job.
func (e *Engine) wasPauseRequested(jobID string) bool {
	e.cancelMu.Lock()
	defer e.cancelMu.Unlock()
	return e.pauseReq[jobID]
}

func (e *Engine) clearPauseRequested(jobID string) {
	e.cancelMu.Lock()
	delete(e.pauseReq, jobID)
	e.cancelMu.Unlock()
}

// PauseAll preempts every active job. Queued jobs have no goroutine; the
// operator gate prevents them from starting, and ResumeAll re-enqueues them.
func (e *Engine) PauseAll(ctx context.Context) {
	active, err := e.jobs.Active(ctx)
	if err != nil {
		slog.Error("operator: listing active jobs to pause", "err", err)
		return
	}
	for _, j := range active {
		if j.State.Terminal() || j.State == job.StateQueued {
			continue
		}
		e.Pause(j.ID)
	}
}

// ResumeAll re-drives paused jobs and re-enqueues queued jobs after a stop or
// temporary hold is lifted.
func (e *Engine) ResumeAll(ctx context.Context) {
	e.resumePaused(ctx, "operator")
	active, err := e.jobs.Active(ctx)
	if err != nil {
		slog.Error("operator: listing active jobs to resume", "err", err)
		return
	}
	for _, j := range active {
		if j.State == job.StateQueued {
			e.Enqueue(j.ID)
		}
	}
}

// Recover resumes every active job after a daemon restart or an unfreeze
// (§23.6): running and queued jobs continue from their last committed state.
// A paused job is resumed only when its pause reason is transient (power,
// operator stop, or kill switch reopened) and the gate is currently open;
// manual and context-floor pauses stay parked for the operator. Every parked
// job's pod is stopped so a restart cannot leave resident sandboxes behind.
func (e *Engine) Recover(ctx context.Context) {
	active, err := e.jobs.Active(ctx)
	if err != nil {
		slog.Error("recovery: listing active jobs", "err", err)
		return
	}
	for _, j := range active {
		if j.State.Terminal() {
			continue
		}
		if j.State == job.StateAwaitingApproval {
			e.stopPod(ctx, j.ID)
			continue
		}
		if j.State == job.StatePaused {
			e.stopPod(ctx, j.ID)
			if !e.resumableOnBoot(ctx, j) {
				continue
			}
			if _, err := e.jobs.Transition(ctx, j.ID, j.PausedFrom); err != nil {
				slog.Error("recovery: resuming paused job", "job", j.ID, "to", j.PausedFrom, "err", err)
				continue
			}
			e.audit(ctx, j.ID, map[string]any{
				"event": "job_resumed", "reason": "recover", "to": string(j.PausedFrom),
			})
		}
		if err := e.jobs.SetRecoveryFlag(ctx, j.ID, "interrupted"); err != nil {
			slog.Error("recovery: marking interrupted", "job", j.ID, "err", err)
		}
		if n, serr := e.state.RecoverSteps(ctx, j.ID); serr != nil {
			slog.Error("recovery: marking uncertain steps", "job", j.ID, "err", serr)
		} else if n > 0 {
			e.audit(ctx, j.ID, map[string]any{"event": "steps_recovered", "uncertain": n})
		}
		slog.Info("resuming job after restart", "job", j.ID, "state", j.State)
		e.Enqueue(j.ID)
	}
}

// resumableOnBoot reports whether a paused job's reason is transient and its
// gate is open. A manual pause or a context-floor pause is deliberately not
// resumed; the operator must act.
func (e *Engine) resumableOnBoot(ctx context.Context, j job.Job) bool {
	if j.PausedFrom == "" {
		return false
	}
	switch e.lastPauseReason(ctx, j.ID) {
	case "power":
		return e.pauseGate == nil || !e.pauseGate.Paused()
	case "operator_stopped":
		return e.operatorGate == nil || e.operatorGate.Allowed()
	case "kill_switch":
		return e.freezer == nil || !e.freezer.Frozen()
	default:
		return false
	}
}

// lastPauseReason reads the most recent job_paused audit reason for a job.
// A missing event is the manual/context-floor case and is not resumable.
func (e *Engine) lastPauseReason(ctx context.Context, jobID string) string {
	if e.db == nil {
		return ""
	}
	events, err := e.db.QueryEvents(ctx, store.EventFilter{JobID: jobID, Category: "jobs"})
	if err != nil {
		return ""
	}
	for i := len(events) - 1; i >= 0; i-- {
		var d struct {
			Event  string `json:"event"`
			Reason string `json:"reason"`
		}
		if json.Unmarshal([]byte(events[i].DataJSON), &d) != nil {
			continue
		}
		if d.Event == "job_paused" {
			return d.Reason
		}
	}
	return ""
}

// ReapIdlePods stops the Job Pods of parked jobs. It is safe to call
// periodically: a paused or awaiting job does not need a resident sandbox,
// and resuming re-stages it on demand.
func (e *Engine) ReapIdlePods(ctx context.Context) {
	active, err := e.jobs.Active(ctx)
	if err != nil {
		slog.Warn("reaper: listing active jobs", "err", err)
		return
	}
	for _, j := range active {
		if j.State == job.StatePaused || j.State == job.StateAwaitingApproval {
			e.stopPod(ctx, j.ID)
		}
	}
}

// pauseReason returns the active stop reason ("kill_switch", "power", or "")
// so the engine's run loop has a single gate and a post-mortem can tell the
// two apart.
func (e *Engine) pauseReason() string {
	if e.freezer.Frozen() {
		return "kill_switch"
	}
	if e.operatorGate != nil && !e.operatorGate.Allowed() {
		return "operator_stopped"
	}
	if e.pauseGate != nil && e.pauseGate.Paused() {
		return "power"
	}
	return ""
}

// ResumePaused re-drives every job parked in `paused` back to its
// paused_from state and enqueues it. It is the §24 wake / AC-restore path:
// the power Supervisor's OnResume calls it when the pause gate reopens. A job
// paused for another reason (e.g. a context-floor violation) simply re-pauses
// on the next run, so this is safe to call broadly.
func (e *Engine) ResumePaused(ctx context.Context) {
	e.resumePaused(ctx, "power")
}

// resumePaused re-drives paused jobs with a caller-supplied reason, so the
// event log distinguishes a power resume from an operator resume.
func (e *Engine) resumePaused(ctx context.Context, reason string) {
	active, err := e.jobs.Active(ctx)
	if err != nil {
		slog.Error("resume: listing active jobs", "err", err)
		return
	}
	for _, j := range active {
		if j.State != job.StatePaused || j.PausedFrom == "" {
			continue
		}
		if _, err := e.jobs.Transition(ctx, j.ID, j.PausedFrom); err != nil {
			slog.Error("resume: transition", "job", j.ID, "err", err)
			continue
		}
		e.audit(ctx, j.ID, map[string]any{
			"event": "job_resumed", "reason": reason, "to": string(j.PausedFrom),
		})
		slog.Info("resume: re-driving paused job", "job", j.ID, "reason", reason, "to", j.PausedFrom)
		e.Enqueue(j.ID)
	}
}
