# ADR 0153 — Durable step ledger for external side effects

**Status:** accepted · **Date:** 2026-11-27 · **Refs:** ARCHITECTURE §8.2,
§23.6; ADR-0006 (atomic transitions), ADR-0027/ADR-0125 (SQLite ownership),
ADR-0131 (engine layering), ADR-0150 (experiment/shadow gate);
`internal/engine/jobstate`, `migrations/0060_job_steps.sql`

## Context

The job state machine is durable: a crash resumes from the last committed
phase. That is sufficient for **state**, but not for **external side effects**.
A phase can commit an accepted artifact to Git, create a HITL request, or call
a tool, then crash before the next job-state write. On resume the phase runs
again and can repeat the effect. The Git-as-undo path already has a content
address and a branch, but no durable record that the commit was attempted,
completed, or left in an uncertain state.

A future non-accepting shadow runner and the controlled tool loop need the same
boundary: a counterfactual must be resumable without duplicating a commit, and a
tool call must be distinguishable from one that never began.

## Decision

1. **A step is the idempotency unit.** `job_steps` stores one row per
   `(job_id, step_key)` with phase, action, args hash, state
   (`pending|running|done|failed|uncertain`), result JSON, error, and attempts.
   The unique key is the durable boundary; it is not a transaction around an
   external system.

2. **`jobstate` owns the table.** It is the only engine package allowed to
   import `internal/store` (Gate G1/ADR-0131). The engine root and phase
   package call the ledger through `*jobstate.Store`; no orchestration package
   opens SQL.

3. **Begin/Finish/Fail/Recover are explicit.** `BeginStep` opens or reopens a
   row; a `done` row keeps its result and is never rewritten. `FinishStep`
   records the result once. `FailStep` records a retryable failure. Boot
   recovery marks every `running` step `uncertain` before re-enqueueing, so a
   resumed phase sees that the previous attempt may have landed instead of
   treating it as complete.

4. **A done step may be reused only when its effect is cacheable.** The Git
   commit path reuses a done commit step; it does not repeat the external
   commit. A tool call whose result cannot be reconstructed may still need to
   run; the ledger records that it was uncertain and the provider-specific
   idempotency check decides.

5. **The ledger is evidence, not a status transition.** It never accepts an
   artifact, changes a job state, or bypasses the comparison/HITL rules. It is
   written best-effort: a ledger write failure is audited and does not turn a
   successful external effect into a failed job.

6. **No HTTP route writes steps.** `StepsForJob` is the inspector/read path;
   the future shadow/tool-loop runner records in-process. This keeps the
   ledger out of the external API and avoids a second write surface.

## Consequences

- A resumed Git commit sees `done` and skips the duplicate commit; a crash
  after the commit but before `FinishStep` leaves `uncertain`, which is
  visible rather than silently replayed.
- The ledger gives the future shadow runner the non-accepting side-effect
  boundary it needs; it does not by itself create a shadow job.
- Artifact writes and tool calls can be wrapped incrementally with one
  `StepKey` per effect. Until then, their existing content-address/primary-key
  behavior remains the safety net.
- A `running`/`uncertain` row is a recovery signal, not a claim that the
  external system is idempotent. Each provider still owns its idempotency
  contract.
- Retention of step rows is a later policy; they are small audit evidence and
  are kept with the job's history for now.
