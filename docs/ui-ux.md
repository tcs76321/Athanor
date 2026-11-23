# Athanor — UI/UX Design Note

**Status:** design note / proposal · **Date:** 2026-10-05 · **Refs:** ARCHITECTURE §20, §22, §27; ADR-0039 (local web UI); `internal/ui`

## 0. Implementation status — 2026-11-22

The 2026-11-22 intake authoring pass:

- **One primary new-project flow.** The top-bar action opens the guided form;
  the conversation remains an optional goal-shaping helper.
- **Refinement is a field header.** Refine, Revert, and the model select sit
  above the input. Auto shows the resolved editing model and reason.
- **Sources are rows.** Each source is a validated http(s) URL or safe local
  path, with allowlist/project-grant status and an inline access request.
- **Directions have a horizon.** Initial MVP directions are separated from
  later bets; one lead plus up to two companions can be composed, and the rest
  are queued for later cycles.
- **Plan Studio.** All plans stay visible; the selected plan is editable,
  per-field Refine works on plans and tasks, a bounded plan editor creates
  revisions, and approval targets a revision. Project intent is editable with a
  regeneration warning.
- **Artifact candidates are diagnostic.** The Library defaults to accepted
  deliverables; candidates show their failed job and evaluation, and only
  accepted artifacts are reviewable.
- **Raw model output** is available in directions and plan generation, with the
  activity log in both places.

## 0a. Implementation status — 2026-11-06

The 2026-11-06 pass closed the biggest presentation and daily-loop gaps:

- **Presentation.** Artifacts render by kind (source, dataset, configuration,
  media, prose); code candidates no longer go through Markdown; multi-file
  trees are per-file; code shows branch/commit; the exact bytes download; and
  any two artifacts can be compared as a structured diff.
- **Trust.** A failed run shows its error and recovery actions; approvals show
  fields and an expiry countdown; alarms resolve from the Inbox; the shell keeps
  freeze, active runs, and waiting approvals visible.
- **Daily loop.** Runs, Digest, background re-index, in-UI push requests, and
  insight promote/mute are reachable without the CLI. Persona routing is
  editable in Setup with installed-model validation.
- **Correctness/polish.** Handler panics are contained; error statuses are
  honest; the error page no longer promises "nothing changed"; the live stream
  catches up after a gap; the model catalog is cached; assets revalidate with an
  ETag; search covers tasks and artifacts by project; project pages bound their
  history.
- **Qualification.** A broader 41-case screen (10-minute default, 20-minute
  deep) records every question, expected answer, actual answer, and failure.
  Models/Qualification show the evidence per model and a small/medium/big
  baseline cast for wide/main/tall; `main` is the medium default
  ([qualification-v2.md](qualification-v2.md)).
- **Accelerators.** Resources and Models show the host GPU/NPU probe; a
  discrete GPU budgets VRAM and reports spill, while unified Apple memory keeps
  the host budget. NPU is inventory-only (ADR-0107).
- **Project attention.** Projects carry operator priority
  (critical/high/medium/low); at most one is critical, and the setting orders
  the dashboard and project list. The project page explains that priority does
  not preempt a running job (ADR-0108).
- **Control and reading.** Discovery, planning, pulls, and qualification are
  cancellable; Watch has a per-phase duration/token timeline; code is
  highlighted with a source-only line gutter; confirmations use a styled
  dialog; Settings adds compact density and six distinct themes with
  palette-accurate previews; timestamps are
  relative; artifact bytes are searchable; the project execution config is
  editable; and `athanor job watch` streams audit events.

## 0b. Prior implementation status — 2026-11-04

The GUI foundation and two-level onboarding are now implemented
([ADR-0095](adr/0095-first-class-gui-and-onboarding.md)):

- **Shell and design system.** A persistent rail (Home, Inbox, Projects,
  Library, Insights, System), Monokai as the base theme plus Ember Paper and
  four alternatives, embedded CSS/JS, a strict CSP, and a vendored HTMX.
- **Machine onboarding.** `/ui/welcome` runs the doctor checks in the browser,
  detects RAM/CPU/disk and proposes editable Job Pod limits, lists installed
  models, self-selects a persona assignment, pulls missing models explicitly,
  offers qualification, records preferences, and completes durably. The
  installer prints and opens the URL.
- **Project onboarding and discovery.** `/ui/projects/{id}/onboarding` runs a
  resumable brief (goal, limits, sources, success), a portfolio discovery pass
  (`internal/discovery`, [ADR-0094](adr/0094-project-discovery-portfolio.md)),
  a selection, then either three reviewable plans
  (`internal/planning`, [ADR-0097](adr/0097-ai-plan-candidates.md)) or the
  deterministic plan; approval creates the task graph. The classic interview
  is retired.
- **Reading and search.** Safe Markdown rendering for artifacts and plans;
  global search over projects, artifacts, jobs, events, and surfaces; HTMX live
  search; a sitemap and command palette.
- **Work surfaces.** Home combines project work and a 24-hour digest; the
  project page has tabs; the watch view has a phase stepper, candidate cards,
  live activity, and raw output behind a disclosure.

Remaining polish is tracked in the implementation plan: richer candidate
comparison, a dedicated Security/Network view (currently events filters),
density controls, and a full visual QA pass at 4K.

## 0c. Prior implementation status — 2026-10-29


The shipped surface now includes the first-use shell (design system, responsive
layout, nav, rendered errors), a **needs-you dashboard** with a 24-hour digest
and recently accepted work, the **blinded review queue**, **project work
history** (tasks → jobs), the **artifact presentation** surface (what/run/cost/
known issues), a **watch timeline** with persisted events, and a read-only
**inspector**: full event log with filters, per-job trace (analysis, model
calls, tool actions, evaluations, context/memory, strategy), every artifact,
compacted memory, chunks, Dormant Index, embeddings, indexed sources, active
chunks, daydream logs, strategy outcomes, and runtime personas/budget/alarms/
HITL/system state. See [ui-inspector.md](ui-inspector.md).

Token counts are always recorded. Exact prompt/response text is opt-in via
`logging.capture_llm_payloads` (default off).

The UI is Athanor's face for a machine that runs unattended. This note records
what ships today, the intended views (§27), the gaps, and a design direction
that respects the project's constraints (loopback-only, no new dependencies,
`html/template` + SSE, local-first).

## 1. What ships today (`internal/ui`)

| Route | View | Notes |
|---|---|---|
| `GET /ui` | **Dashboard** | active/terminal jobs, pending approvals, household mode (Deep/Full/Lite/Stopped, Auto, temporary holds), freeze state, 24-hour digest, recently accepted; live phase via `/ui/events/stream` (SSE) |
| `GET /ui/models` | **Models** | post-onboarding pool membership, machine score, measured ranking, smoke/deep qualification |
| `GET /ui/projects`, `/ui/projects/{id}` | **Projects** | artifact history with an LCS diff against the superseded version |
| `GET /ui/corrections`, `POST` | **Corrections** | the mandatory §18.4 rejection form; mute/edit/promote |
| `GET /ui/statistics` | **Statistics** | read-only; strategy insights with evidence |
| `GET /ui/jobs/{id}` (+`/stream`, `/note`, `/control`) | **Watch** | streamed tokens + events, interruption notes, pause/resume/cancel/retry |
| `POST /ui/approvals/{id}` | **Approvals** | approve/reject/defer inline on the dashboard |

Mounted at `/ui` on the loopback listener (ADR-0039); stdlib only.

## 2. Intended vs shipped (ARCHITECTURE §27)

| §27 view | Status | Gap |
|---|---|---|
| Dashboard | ✅ shipped | household mode/daydream state and reason surfaced; resource usage and alarms still thin |
| Watch | ✅ shipped | candidate diff view, evaluation-score timeline are thin |
| Approvals | ◑ inline | no dedicated queue depth/badge, no risk-level grouping |
| Projects | ✅ shipped | no task-DAG visualizer |
| Artifacts | ◑ in Projects | no standalone browser, no open-in-workspace, no export button |
| Memory Browser | ❌ | Dormant Index viewer, compaction layers, retrieval test tool |
| Network Log | ❌ | allowed/denied/rate-limited requests; reader-mode status |
| Security View | ❌ | quarantined files, scan failures, injection detections, alarm history, kill switch |
| Statistics | ◑ read-only | approval/rejection rates, token usage per persona/project, duration, budgets |
| Settings | ❌ | personas, floors, power, allowlist, backup, budgets |
| Morning Digest | ❌ | async overnight summary |
| First-run onboarding | ✅ | `/ui/welcome` checks the environment, lets the operator edit and apply Job Pod limits (the Core restarts itself through its supervisor), builds the model pool (add/remove, recommendations, a four-model floor), measures and ranks the pool per capability, records preferences, and hands off to the first project. |

## 3. Design principles (for *this* machine)

1. **Calm by default, loud when it matters.** A 24/7 furnace should look idle
   and healthy at a glance, and demand attention only for approvals, alarms, and
   failures. No vanity charts.
2. **The Watch is the product.** For an autonomous agent, watching work unfold —
   phases, tokens, tool calls, tests, the judge's verdict — is the core
   experience, not a sidebar.
3. **HITL is a first-class queue, not a modal.** Approvals need low latency,
   clear risk, expiry visibility, and a decision record. (§20)
4. **Safety is visible.** Quarantines, gate status, and the kill switch should
   be as prominent as activity — users should *see* containment working.
5. **Local, honest, and quiet.** Loopback-only, no telemetry, no external
   fonts/CDNs (offline must work). Prefer server-rendered HTML + SSE over a JS
   framework; the project's stack discipline applies to the front end too.
6. **Progressive disclosure.** Dashboard → project → job → artifact → raw event.
   Never show the raw event log first; always allow drilling to it.

## 4. Information architecture

A single left rail (or top nav), ordered by frequency of need:

```
Dashboard · Approvals (badge) · Projects · Memory · Network · Security · Statistics · Settings
```

Watch is reached from Dashboard/Projects, not the rail. A persistent **status
strip** shows freeze state, power state, active job count, and pending
approvals, on every screen.

## 5. Key flows

**First run.** Replace the CLI-only path with a guided flow: environment check
(`doctor` results), persona/model mapping with pull buttons, then *create the
first project* (name, goal, optional repository, criteria) — **never a chat
box** (§30.3). The user does not choose an archetype; the system infers the
capability set and shows it read-only (ADR-0093). End state: a project queued or
running, and a clear "what happens next".

**Submit a goal.** A form with the goal and optional criteria. Show the inferred
task capability and the resolved verification (the detected repository test
command, schema, or declared checks) read-only, plus the resolved budget and
compute plan once F4 lands ("N candidates / verifier-first") so the user
understands the cost.

**Watch a job.** Phase tree with the current phase highlighted; live token
stream; tool-call log with input/output; test output; candidate cards with
evaluation scores; the comparison verdict with reasons. Controls: pause / stop /
retry / note. An interruption note is queued to the next safe point (§20.4) and
the UI must say so ("note queued — applied at next phase").

**Approve/reject.** The queue shows project, task, job, risk, reason, requested
action, and **expiry countdown**. Approve/reject/modify/defer; every decision is
recorded. A rejected artifact opens the §18.4 structured form inline.

**Review an artifact.** Versioned list with status badges, a diff against the
prior version, the `EvaluationRecord`, the Git commit on the agent branch, and
**Open in workspace** / **Export**.

**Correct.** The structured rejection form (category, severity, reason, desired
behavior, scope) with immediate feedback that a `CorrectionRecord` was created
and will be injected into future prompts.

**Morning digest.** After an idle/overnight period: completed DAGs, drafts and
accepted artifacts, failures, pending approvals, daydream output, token usage —
one scrollable page, links into everything. (§27.2)

## 6. Screen notes (prioritized)

- **Dashboard:** jobs grouped Active / Needs attention / Done; approvals card
  with count + oldest age; alarms ribbon; freeze control with confirm. Live
  phase updates via SSE.
- **Watch:** the deepest view; keep it fast and text-first. Candidate cards
  should show side-by-side diffs and the judge's `missing_criteria`.
- **Approvals:** the dedicated queue, sorted by risk then age; expiry visible.
- **Security:** quarantined files with the deciding scanner's reason, scan
  failures, injection detections; kill switch and sandbox status; a link to the
  Gate status. This view is the trust surface.
- **Memory:** Dormant Index viewer (chunk id, path, line range, 1-line summary),
  compaction layers with their Temp-0 provenance, and a **retrieval test tool**
  (query memory → see scored hits) — this is a debugging *and* trust feature.
- **Network:** allowed/denied/rate-limited fetches, reader-mode outcome,
  truncated responses. Default-deny should be legible, not scary.
- **Statistics:** approval/rejection rate and categories, token/cost by
  persona/project, duration, budget usage, strategy win rates + active insights
  with inline evidence. Read-only, honest about cohort sizes.
- **Settings:** personas/models, context floors, power policy, network allowlist,
  backup, budgets, workspace paths — each with the current effective value and
  where it came from (config file vs default).

## 7. Constraints and mechanics

- **Stack:** `html/template` + SSE + a little progressive-enhancement JS; no new
  dependencies (AGENTS/deps policy). System fonts or self-hosted assets only.
- **Bindings:** loopback only (§21.8); remote access via SSH port forwarding.
- **State:** every mutating action is a normal HTML form POST (works with JS
  off); SSE enhances.
- **Accessibility:** keyboard-first, focus-visible, semantic headings, color not
  the sole signal (status has text + color), reduced-motion respected.
- **Destructive actions** (freeze, cancel, delete) confirm and state their
  reversibility. HITL expiry is always shown so silence is never ambiguous.

## 8. Phasing

1. **Polish the shipped views** (Dashboard, Watch, Approvals, Projects): state
   strip, approvals badge/expiry, candidate diffs, alarms.
2. **Trust surfaces:** Security view + Network log (visibility into containment).
3. **Memory Browser + retrieval test tool** (makes the MCE legible and
   debuggable).
4. **Statistics depth + Morning Digest.**
5. **First-run onboarding** (align with M7 `doctor` + packaging).

## 9. Open questions

- Should the digest be a screen, an email/notification, or both? (Local-first
  suggests a screen by default; notifications are opt-in and HITL-scoped.)
- How much of the raw `EventLog` should be exposed vs a curated timeline? (Raw
  log is a power-user tool; default to curated.)
- Dark/light theming, and whether to persist UI preferences in
  `system_state` or per-project.
