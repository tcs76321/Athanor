# ADR 0152 — Interactive inference counts against the horizon window

**Status:** accepted · **Date:** 2026-11-27 · **Refs:** ADR-0091 (horizon
budget), ADR-0132 (intake), ADR-0105 (field assist); `internal/budget`,
`migrations/0059_budget_interactive.sql`, `cmd/athanor`

## Context

The horizon ledger (ADR-0091) allocates tokens and wall time to **jobs**. The
first-use flows — field assist, discovery, planning, and the architect
conversation — call a model directly, outside a job. Their tokens were recorded
in their own session/progress rows (planning) or not at all (assist), and they
never reduced the window's remaining capacity. Background admission therefore
did not see interactive spend, and `Status` under-reported what the operator had
actually consumed.

The calls are operator-initiated, so they must not be blocked by a background
reserve. They should still count against the same total window, because
"the night's compute" is a single budget.

## Decision

1. **A separate spend record.** `budget_interactive_spend` stores one row per
   interactive model call: window, kind (`assist`, `discovery`, `planning`,
   `architect`), optional project, model, tokens, wall time. It is not a grant
   and does not carry a job foreign key; the call is not a job.

2. **`Ledger.SpendInteractive` records; it does not admit.** The call has
   already been allowed to use the interactive ceiling. The method ensures the
   window row, inserts the spend, and returns. Invalid negative values are
   rejected; a disabled ledger is a no-op. The write is best-effort from the
   caller's perspective: accounting must never fail an interactive request.

3. **Committed spend is grants plus interactive spend.** `committedIn` now adds
   the interactive rows, so `Status`, background remaining, and job admission
   all see the same total. An interactive call may push committed spend over
   the ceiling; the remaining values clamp at zero rather than inventing
   capacity.

4. **Only operator-initiated flows count.** Compaction, consolidation, and
   daydream calls are not interactive; they already run under the job/background
   path. Qualification is recorded as its own kind when it calls a model
   directly.

5. **Telemetry remains job-scoped for now.** `internal/telemetry` reports
   terminal jobs; interactive spend is visible through `budget.Status` and the
   runtime settings view. A later telemetry field can add it without changing
   the ledger shape.

## Consequences

- The window's committed and remaining numbers are truthful across jobs and
  interactive authoring.
- Background work cannot consume tokens an interactive call already spent.
- A very large interactive call can exhaust the window; the operator sees the
  clamped state and can raise the ceiling or wait for the reset.
- No new admission path or HITL gate is introduced.
