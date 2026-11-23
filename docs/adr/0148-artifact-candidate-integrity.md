# ADR-0148 — Artifact candidates, data format, and accepted-only reviews

**Status:** accepted · **Date:** 2026-11-22 · **Refs:**
[ADR-0009](0009-engine-pod-wiring.md),
[ADR-0070](0070-declared-checks.md),
[ADR-0089](0089-artifact-review-queue.md).

## Context

A failed data job left a `proposal` draft whose entire content was a planning
preamble ("I'll start by checking whether I have any tools…"). The project had
no declared JSON Schema, so no deterministic data verifier applied, and the
artifact page presented the draft as "What was built", claimed the judge decided
acceptance, and allowed a human review of a non-accepted candidate.

Candidates must remain visible for diagnosis. They must not look like
deliverables, and a human rating of a candidate must not enter the accepted-work
record.

## Decision

1. **Every `data` candidate must be JSON.** A hard `data-format` verifier
   applies with or without a schema. It accepts a bare value, a fenced value, or
   one extractable value with wrapper prose; anything else fails. The prompt
   carries a pinned data-output contract even when no schema exists.
2. **Planning narration is not an artifact.** A narrow hard verifier rejects
   short text/document outputs that are only a planning or tool preamble.
3. **Candidates are labeled as candidates.** The artifact page says
   "Candidate, not a deliverable", shows the job state and failure, shows
   evaluation reasons, hides "How to use it", and never claims acceptance.
4. **Only accepted artifacts are reviewable.** The handler and
   `internal/review` reject other statuses, and a database trigger closes direct
   SQL writes.
5. **The Library defaults to deliverables.** Accepted and superseded artifacts
   are the default filter; candidates, rejected output, and all artifacts remain
   available through explicit filters.

## Consequences

- A data task without a schema now has a deterministic format edge instead of a
  judge-only decision; benchmark `engine_accepted` may change while external
  labels do not.
- Failed candidates remain in the artifact store and inspector, but cannot be
  exported, reviewed, or mistaken for the project’s output.
- Existing reviews on candidates remain visible as legacy rows and are excluded
  from acceptance statistics.
