# ADR 0149 — Quality and cost telemetry is a first-class read path

**Status:** accepted · **Date:** 2026-11-27 · **Refs:** ADR-0091 (horizon
budget), ADR-0119 (process scorecard), ADR-0127 (retention), ADR-0136 (v5
benchmark), ADR-0144 (capacity); ARCHITECTURE §28.2; `internal/telemetry`,
`internal/store`, `internal/strategy`, `internal/evaluation`

## Context

Athanor records token counts on every `llm_call` event, a token cost on every
strategy outcome, and a process scorecard at terminal state. The UI exposes
captured outcomes in a table, and the benchmark reports its own arms. What is
missing is the operator-facing answer to the question the 0.0.0 plan makes
central: **did the work earn its cost?**

The v5 evidence already shows why this matters. The full arm costs roughly
1.65×–2.10× the single arm on foundation tasks against a 1.5× envelope, while
quality is `not_measured`. Without a live per-job cost/quality read path, the
product cannot tune candidate count, reflection, search depth, or model
routing from its own use, and the benchmark remains the only place the question
is asked.

The event log, strategy outcomes, evaluation records, artifacts, and jobs
already contain the raw facts. Recomputing them on demand is cheap for a
window, needs no new write path, and cannot change job behavior.

## Decision

1. **Telemetry is a read-only projection.** `internal/telemetry` derives a
   report from immutable rows: terminal jobs, `llm_call` and mechanism events,
   strategy outcomes, evaluation records, and accepted artifacts. It never
   writes, never calls a model, and never changes acceptance or scheduling.

2. **Cost is reported in the units the system already records.** Prompt,
   completion, reasoning, and total tokens; wall time; per-phase and per-model
   breakdowns. Energy (joules) is a later additive field, not a fabricated
   estimate. Completion tokens already include hidden reasoning, so total
   tokens are prompt + completion; reasoning is reported separately.

3. **Quality is grounded, not judged.** The report counts accepted-new and
   accepted-previous outcomes separately, carries the accepted artifact's score,
   and surfaces the process verdict. It does not ask an LLM to score a job.
   Judge agreement remains a benchmark/probe concern.

4. **One report shape serves API, CLI, and UI.** `telemetry.Build` is the single
   read path. The HTTP surface exposes it as `GET /metrics`; the CLI prints a
   compact summary; the Statistics view renders the same report. This prevents
   three slightly different definitions of "cost per accepted artifact".

5. **On-demand first; materialize only on evidence.** The first implementation
   joins the event log for a bounded window (default 2,000 terminal jobs). If a
   real window becomes slow, a materialized table is a later migration; the
   report shape does not change.

6. **The config flag is an operator read control, not a behavior switch.**
   `telemetry.enabled` (default true) controls whether the read endpoints are
   exposed. Disabling telemetry does not stop the event log or token
   accounting; those are audit invariants.

## Consequences

- The operator can see tokens per accepted artifact, accepted artifacts per
  million tokens, quality per million tokens, and per-phase/per-model spend.
- The benchmark and real-use evidence share a vocabulary, so a strategy change
  can be compared in both without translating metrics.
- The report can be wrong if an event is missing; it must therefore expose the
  jobs it counted and never imply completeness. Missing scores are zero, not
  invented.
- A later energy adapter adds joules without changing the report's identity.
- Shadow-arm comparison, precedent for auto-tuning, is a separate decision
  (experiments); this ADR only establishes the read path it will write to.
