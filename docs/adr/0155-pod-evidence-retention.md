# ADR 0155 — Retain pod execution evidence and bound tools honestly

**Status:** accepted · **Date:** 2026-11-27 · **Refs:** ADR-0024 (Job Pod
lifecycle), ADR-0082 (repository snapshot), ADR-0113 (observation), ADR-0153
(step ledger); `job_steps`, `tool_results`, `pod_lifecycle`, `jobpod`

## Context

Job Pods are destroyed at terminal state. The accepted artifact survives, but
the evidence behind a pass/fail could disappear with the container: the full
test/lint output, the container log, and the exact repository snapshot identity.
The pod client already caps one stream at 256 KiB, but only `execute_code`
persisted its result (as a JSON artifact); `run_tests` kept a 2,000-character
tail in an event, and `lint` kept only pass/fail. A failed suite was therefore
hard to diagnose after the pod was gone.

Separately, the tool deadline was a hard-coded 5 minutes (or the evaluating
phase budget, whichever was smaller). A legitimate repository suite longer than
5 minutes was killed and soft-failed the candidate even when the operator had
raised the phase budget.

## Decision

1. **A typed `tool_results` table is the command evidence of record.** One row
   per `(job_id, step_key)` stores tool, phase, candidate index, command, exit
   code, bounded stdout/stderr, truncation flags, and duration. It is separate
   from artifacts: a failed test has no accepted artifact but still has
   post-mortem evidence. A resumed candidate upserts instead of duplicating.

2. **Every pod command path records evidence.** `run_tests`, `lint`, and
   `execute_code` write a tool result; the existing artifact/audit paths remain.
   The 256 KiB stream cap is repeated at the evidence layer so a future executor
   cannot grow a SQLite row without a visible truncation flag.

3. **Pod teardown captures a bounded log tail and lifecycle events.** The
   lifecycle adapter records `pod_started` (image, limits, repo presence),
   `pod_snapshot` (HEAD:tree identity), `pod_log_tail`, and `pod_stopped`
   (duration). The log tail is bounded and the events are ordinary audit rows,
   so retention applies.

4. **The exact snapshot identity is recorded.** The Git snapshotter returns
   `HEAD:tree`; a later HEAD move no longer makes a failed test impossible to
   reproduce. The snapshot directory itself is still removed.

5. **Tool wall time is configurable and no longer a hidden 5-minute constant.**
   `execution.tool_wall_time` defaults to 15m and is still capped by the
   evaluating phase budget. An operator who legitimately needs a 20-minute suite
   raises both the phase budget and this value deliberately.

6. **Teardown remains destructive.** The pod, scratch tree, and installed
   packages are still removed. This ADR retains evidence and identity, not the
   container or its mutable workspace.

7. **A bounded workspace manifest is captured before teardown.** The adapter
   runs a fixed `find` over `/tmp/work`, records up to 500 paths with sizes in a
   `pod_workspace_manifest` event, and never copies file contents. This keeps
   generated coverage/intermediate files visible without retaining the tree.

## Consequences

- A failing suite can be diagnosed from the retained command output instead of a
  2k tail.
- A large suite is no longer failed by a hard-coded 5m tool cap; it is bounded
  by the operator’s phase/tool budgets.
- The event log gains pod lifecycle and log-tail rows; retention now covers
  them with the other events. `tool_results` rows are retained with the job
  history for now; a dedicated prune window is a later retention policy.
- The exact repository snapshot is reproducible from Git even though the staged
  copy is gone.
- Generated workspace files remain absent, but their paths/sizes are visible in
  the bounded manifest; full contents still require an artifact or a dedicated
  capture policy.
- Artifact content is still not part of the SQLite backup; that remains a
  separate backup-scope decision.
