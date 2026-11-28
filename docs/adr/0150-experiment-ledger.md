# ADR 0150 — Experiment runs are a separate ledger; shadow execution is gated

**Status:** accepted · **Date:** 2026-11-27 · **Refs:** ADR-0149 (telemetry),
ADR-0091 (horizon budget), ADR-0119 (process scorecard), ADR-0136 (v5
benchmark); `internal/experiment`, `migrations/0058_experiment_runs.sql`

## Context

The operator needs to know whether an arm — single-shot, the full panel, a
future search mode, or a different model — earned its cost. `strategy_outcomes`
records what the accepted job actually did, and `internal/telemetry` projects
that history. Neither can represent a **counterfactual**: a run that was made to
measure a cheaper or more expensive arm without accepting its artifact.

A counterfactual run must be able to write its evidence while being structurally
unable to accept an artifact or create a Git commit. The engine currently has no
"non-accepting job" mode, and adding one before a durable step ledger would make
recovery ambiguous: a crash mid-shadow could leave a half-run with no
idempotency boundary.

## Decision

1. **The ledger ships first.** `experiment_runs` records one row per arm:
   kind (`shadow`, `ab`, `probe`), optional project/task and subject/shadow job
   ids, arm, model, tokens, wall time, score, accepted flag, result, and a
   bounded details map. It is deliberately not a foreign-key child of jobs or
   projects: the evidence must outlive the entities it describes.

2. **The ledger is read-only from the product surface.**
   `GET /experiments` and `athanor experiments` expose recent runs and a
   deterministic per-arm summary (`accept rate`, `tokens per accepted`,
   `score per 1M tokens`). No HTTP route writes a run; a future runner records
   in-process.

3. **Shadow execution is gated on durable steps.** A shadow runner must:
   - create a non-accepting job mode that cannot commit or promote an artifact;
   - be idempotent across a crash;
   - be budget- and operator-gated, so it never delays operator work;
   - record the subject/shadow pair and the arm in this ledger.

   Those requirements belong to the durable step ledger and the tool-loop
   phase. Shipping a best-effort shadow before them would violate the recovery
   and HITL invariants for a measurement-only feature.

4. **Comparison is deterministic.** `experiment.Summarize` groups by arm and
   computes ratios with zero denominators reported as zero. It does not ask a
   model to rank arms.

5. **The ledger does not change acceptance.** A shadow/accepted flag is
   evidence, not a status transition. Only the normal comparison path can
   accept an artifact.

## Consequences

- The measurement vocabulary is ready before the runner exists; the benchmark
  and a future shadow runner can write the same shape.
- Until the durable-step slice lands, the ledger is intentionally empty in a
  normal install. `athanor experiments` says so instead of inventing data.
- A future runner adds no schema change; it adds a writer and a non-accepting
  job mode behind a default-off flag.
- The per-arm summary is the input to auto-tuning, but auto-tuning remains a
  separate decision and default-off until enough runs exist.
