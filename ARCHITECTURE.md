# Athanor — System Architecture

An *athanor* is an alchemical furnace designed to burn continuously without interruption. Athanor is a local-first, container-native, semi-autonomous agent system designed for continuous 24/7 operation. This document is the canonical description of how it works.

---

## 1. Design Principles

- **Local-first.** Storage, inference, and execution stay on your hardware by default. Cloud inference is optional, budget-gated, and requires explicit approval.
- **Containment-based trust.** Contained + reversible = no approval needed. External OR irreversible = approval required.
- **Ephemeral execution.** Every task runs in a fresh, hardened, rootless Job Pod, destroyed on completion. Post-mortem evidence is captured in logs and artifact records, not live containers.
- **Generalized but coding focused.** Coding is central to the architecture and function but not a singular and limiting consideration.
- **Git as undo.** All code modifications are atomic commits on agent-created branches.
- **Lossless over lossy.** Critical context is never summarized away — it is structurally divided and swapped. Compaction, when used, is deterministic (Temperature 0.0).
- **Deterministic judgment.** Evaluation and comparison always run on the `security` persona at Temperature 0.0. Generation explores; judgment does not.
- **Hardware-adaptive.** Ollama handles physical device routing (GPU/CPU). The Core handles capacity planning (context feasibility, OOM prevention) and performance guarding.
- **Agentic context floors.** Agentic work fails at low context. We enforce strict minimum context windows and recommend model changes rather than cripple the context.
- **Feedback compounds.** Rejections with structured reasons are stored as `CorrectionRecord`s and injected into future prompts.
- **Mountains and rivers.** Security constraints never change. Prompts and strategies evolve.
- **Project-first, not chat-first.** The primary unit of interaction is a bounded project with a goal, repository, capabilities, and acceptance criteria — not a generic chat window.
- **Test and lint everything.** TDD at integration scale. Security tests for adversarial vectors. Scanning at multiple checkpoints.
- **Append-only audit logs.** Everything leaves a footprint. Prompt regressions tracked. Winning strategies analyzed and reused. Losing strategies analyzed and remembered.

---

## 2. Stack

| Layer | Technology |
|---|---|
| Core Pod services (state, MCE, DAG, dialectical engine, gateway, scanner, UI) | **Go** |
| Sandbox / execution isolation | **Rootless Podman** (Core Pod + ephemeral Job Pods) |
| Persistent state | **SQLite** (WAL, FTS5) |
| LLM inference | **Ollama** (default backend, REST API) |
| Web extraction | **Go `net/http` + `codeberg.org/readeck/go-readability/v2` + `bluemonday`** (Reader Mode) |

> **Note (Reader Mode dep):** ARCHITECTURE originally named
> `github.com/go-shiori/go-readability`; that module is deprecated upstream
> ("use codeberg.org/readeck/go-readability/v2 instead"). We depend on the
> maintained continuation at v2.1.2 — see [ADR-0018](docs/adr/0018-reader-mode.md) §1.
| Malware / threat scanning | **ClamAV**, **YARA** (optional but recommended) |
| Filesystem events | **`fsnotify`** (airlock ingress watcher) |

> **Note (macOS):** Rootless Podman runs inside a VM (`podman machine`) on macOS. The Host Adapter accounts for this VM's overhead in memory budgeting, and sleep/wake coordination includes the podman machine lifecycle. See §12.3 and §30.

---

## 3. System Topology

```text
┌──────────────────────────────────────────────────────────────┐
│ Host Operating System                                        │
│                                                              │
│  ┌────────────────────┐                                      │
│  │   Host Adapter     │  Minimal OS bridge                   │
│  │  (power, sleep,    │  (tray, fsnotify, Podman lifecycle)  │
│  │   idle, fsnotify)  │                                      │
│  └─────────┬──────────┘                                      │
│            │ starts/manages                                  │
│            ▼                                                 │
│  ┌───────────────────────────────────────────────────────┐   │
│  │                    Core Pod (Go)                      │   │
│  │  ┌─────────┐ ┌─────────┐ ┌─────────┐ ┌─────────┐      │   │
│  │  │  core   │ │ gateway │ │ scanner │ │   ui    │      │   │
│  │  │ (state, │ │ (egress,│ │ (ClamAV,│ │ (watch, │      │   │
│  │  │  MCE,   │ │ reader, │ │  YARA,  │ │  HITL,  │      │   │
│  │  │  DAG,   │ │ cred    │ │ airlock)│ │  dash)  │      │   │
│  │  │ dialect)│ │ broker) │ │         │ │         │      │   │
│  │  └────┬────┘ └────┬────┘ └────┬────┘ └────┬────┘      │   │
│  │       └───────────┴───────────┴───────────┘           │   │
│  └───────────────────────────┬───────────────────────────┘   │
│                              │                               │
│              ┌───────────────┼───────────────┐               │
│              ▼               ▼               ▼               │
│        ┌──────────┐    ┌──────────┐    ┌──────────┐          │
│        │  SQLite  │    │  Ollama  │    │  Job Pod │          │
│        │  (WAL)   │    │ Inference│    │ Ephemeral│          │
│        │  State   │    │ Engine   │    │ Execution│          │
│        │  + vec   │    │          │    │          │          │
│        └──────────┘    └──────────┘    └────┬─────┘          │
│                                              │               │
│                                              ▼               │
│                                     Isolated Execution       │
│                                     (read-only rootfs,      │
│                                      no host net,           │
│                                      /workspace + /tmp)     │
└──────────────────────────────────────────────────────────────┘
```

The Core is the **sole router**. No component communicates peer-to-peer.

### 3.1 Isolation Rules

Job Pods may communicate **only** with:

- The Core internal API (via restricted localhost socket).
- The per-job token directory at `/run/athanor`, only when the opt-in
  pod→Core mount is enabled (`Spec.MountToken`); the default path keeps the
  token in the Core.
- A staged repository snapshot (read-only at `/workspace/repo`) — the first
  approved workspace volume (ADR-0082). The Core stages tracked files under its
  own state directory; no host repository path is mounted directly into a Job
  Pod.

The Core Pod itself mounts one operator-controlled host repositories directory
at the same absolute path (`~/athanor/repos` by default, ADR-0123). That is the
boundary from which it reads a real repository and stages the per-job snapshot;
it is not exposed to Job Pods.

Read-only skill volumes are deferred with the skills runtime
([ADR-0079](docs/adr/0079-no-skills-runtime.md)).

Job Pods may **not** directly access:

- Ollama or any inference endpoint.
- The public internet.
- The host filesystem outside approved mounts.
- The Podman socket.
- The Core SQLite database.
- Other Job Pods.
- User credentials.

### 3.2 Internal API Authentication

Every job receives a per-job bearer token scoped to its job ID at creation
time. The Core internal API validates this token on every request, enforces the
tool allowlist for that job, and revokes the token at teardown. The token is
reused for the job's lifetime (it is not single-use per request). Tokens are
delivered in memory to the Core's internal runner — never via environment
variables or command-line arguments. A read-only bind mount at
`/run/athanor` is available only when a future pod→Core direction needs it
(`Spec.MountToken`); the default Core→pod exec path does not expose the
secret to untrusted candidate code.

> **Direction note (ADR-0024).** The live execution path is **Core → Job Pod**
> via `podman exec`; a `--network=none` pod cannot call the loopback internal
> API. The token authenticates the Core's hop to its own internal API, and the
> pod→daemon direction (context, heartbeat, log) remains a declared surface for
> a future restricted-internal network. It is not a dependency of execution.

---

## 4. Directory Layout

```text
~/athanor/
├── config.yaml                  # User configuration
├── state/
│   ├── athanor.db               # SQLite (WAL mode, FTS5, sqlite-vec)
│   ├── logs/                    # Structured JSON logs
│   ├── backups/                 # Auto-backups
│   └── migrations/              # Forward-only schema migrations
├── workspace/
│   ├── inbox/                   # File airlock ingress
│   ├── output/                  # File airlock egress
│   ├── projects/                # Per-project repositories
│   ├── scratch/                 # Temporary job working files
│   └── quarantine/              # Suspicious/rejected files
├── skills/                      # Python skills (OCI or directory)
├── prompts/                     # User-editable prompt templates
└── exports/                     # Artifact exports
```

### Persistence Rules

- `state/` should use a Podman-managed volume if host filesystem locking is unreliable.
- `workspace/` must be host-visible for user inspection.
- `inbox/` and `output/` form the file airlock boundary.
- `quarantine/` stores rejected or suspicious files, isolated from the workspace.

---

## 5. Object Model

| Object | Purpose |
|---|---|
| `Project` | Bounded context for goals, documents, preferences, tasks, artifacts, corrections |
| `Goal` | High-level mission (20–500 chars) |
| `Task` | Unit of work in a DAG; includes `AcceptanceCriteria` and budget |
| `Job` | One execution instance of a task (runs the Dialectical Engine) |
| `Action` | One tool invocation inside a job |
| `Artifact` | Versioned output (code, document, dataset, proposal, media, evaluation) |
| `Skill` | Reusable, versioned Python capability with declared permissions |
| `PromptTemplate` | Versioned prompt definition (static, runtime, user, meta, skill, eval) |
| `ContextBundle` | Selected context items for a specific job |
| `AcceptanceCriteria` | Explicit, testable success conditions for a task |
| `EvaluationRecord` | Deterministic judge/test output comparing artifacts |
| `CorrectionRecord` | Structured negative feedback derived from failures |
| `StrategyProfile` | Record of the personas, temperatures, templates, and candidate counts a job actually used |
| `StrategyOutcome` | Immutable per-job result linked to a profile (acceptance, score, cost, retries) |
| `StrategyInsight` | Derived winning/losing process pattern with evidence, scope, and lifecycle status |
| `ExplorationPath` | Configured multi-step prompt/temperature sequence |
| `HITLRequest` | Approval or user-input request with severity and expiry |
| `EventLog` | Append-only audit trail |
| `NetworkRule` | Egress allowlist entry |
| `ModelPersona` | Abstract model role (wide, tall, main, security, alternative) |
| `DormantIndex` | Table of contents for lossless context chunks available for swapping |
| `DaydreamLog` | Record of idle-time exploration and memory consolidation |

---

## 6. Project Model & Capabilities

### 6.1 Project Fields

```yaml
id: uuid
name: derived-from-goal-or-explicit
goal: "One sentence describing the objective (3-500 chars)."
capabilities:                 # inferred from the goal + repository, not chosen
  - code
  - document
repository_path: optional
boundaries: optional          # one free-text limits/exclusions list
sources: optional             # allowlisted URLs the project may read
onramp: direct | explore      # inferred at create; operator may override
priority: medium               # critical | high | medium | low; one critical max
```

A project is created from **one required field, the goal**
([ADR-0132](docs/adr/0132-project-intake-one-intent.md)). Name, repository,
boundaries, and sources are optional context on the same record; there is no
separate brief, project-level criteria field, or stored intake status. The
intake stage is derived from durable artifacts: directions chosen, plan
approved, tasks exist.

A project has **no operator-selected archetype** ([ADR-0093](docs/adr/0093-project-capabilities-not-archetypes.md)).
The capability set is a deterministic, auditable inference: a code repository adds
`code`, a README adds `document`, a goal about JSON/CSV adds `data`, and prose
goals add `text`. A project can produce several kinds of work over its life.

`priority` is the operator's attention signal, not a preemption policy. It
orders the dashboard and project list; at most one project is `critical`, and
assigning a new critical project demotes the previous one to `high`
([ADR-0108](docs/adr/0108-project-priority.md)).

### 6.2 Task Capabilities

Each task has one **primary capability** — the kind of its final artifact. It is
inferred from the task description, the project capability set, and the
repository. Tasks in one project may differ: a code project can contain a
document task, a data task, or a text task without being recreated.

| Capability | Verification |
|---|---|
| `code` | Run the repository's detected test command (or an explicit override) and lint; require a passing artifact when the code gates are on |
| `data` | Validate against the declared JSON Schema; optional declared array checks |
| `document` | Declared structural checks and parsed criteria |
| `text` | Declared structural checks and parsed criteria |
| `media` | Judge-advisory (deterministic verifier deferred) |

The test command is **repository-owned**. Resolution order is an explicit
execution override (benchmark/tests only) → a detected command
(`go.mod`, `pyproject.toml`/`pytest.ini`, `package.json`, `Cargo.toml`,
`Makefile`, `pom.xml`, `build.gradle`, `composer.json`) → no command. A code
task with no detected command records `tests_skipped` and falls through to the
judge; it does not invent `pytest -q`.

> **Implementation status (ADR-0093).** Migration 0033 adds
> `projects.capabilities_json` and `tasks.capability`; migration 0054 removes
> the legacy `projects.archetype` column and the API no longer emits or accepts
> an archetype field. A subset of execution is modeled as
> `projects.execution_json` ([ADR-0031](docs/adr/0031-project-execution-config.md)):
> `test_command` (advanced override), `build_command`, `linters`,
> `fixture_path`, `data_schema` (the JSON Schema a `data` candidate is verified
> against by `internal/verify`), and `checks` (the declared machine-checkable
> constraints a `text`/`document` candidate is verified against, plus the
> `data` array checks — `array_length`, `array_unique_by`, `array_sorted_by`,
> `json_field_matches` — added by the 2026-11-06 ADR-0070 amendment). The
> UI/API/CLI default path
> does not expose an archetype or test command. `language` is still closed at
> `python` in the internal API; `run_command` and `documentation_required` are
> not yet consulted. See ROADMAP F3.

---

## 7. Autonomous DAG Decomposition

When a `Goal` is submitted, Athanor uses the `tall` persona to autonomously decompose it into a Directed Acyclic Graph (DAG) of `Task` objects.

### 7.1 Decomposition Workflow

1. Read Goal, Project Context, and the project’s inferred capabilities.
2. Generate Task tree as a DAG:
   - Identify logical phases (schema, implementation, tests, documentation).
   - Create leaf tasks with explicit `AcceptanceCriteria`.
   - Define dependency edges (e.g., `implement_api` depends on `define_schema`).
3. Validate DAG:
   - Check for cycles.
   - Ensure every leaf task has at least one `AcceptanceCriteria`.
   - Ensure budget allocation is feasible.
4. Submit DAG to user for quick approval (optional; can be auto-approved for trusted goals).
5. Execute tasks respecting dependency order.

> **Implementation status (M6-T1).** Decomposition is built as an explicit
> Core step: the pure `internal/dag` package parses the model's structured
> output and validates it deterministically (keys, references, acyclicity,
> depth/node/leaf-coverage/budget bounds), and `internal/decompose` drives the
> `tall` persona — retrying a parse or validation failure once with `main` —
> before persisting the graph through `project.CreateDAG`
> ([ADR-0032](docs/adr/0032-dag-decomposition.md), [plan](docs/m6-plan.md)).
> It is exposed as `athanor goal decompose` and
> `POST /projects/{id}/decompose`. The dependency scheduler that executes a
> DAG landed in **M6-T2** ([ADR-0033](docs/adr/0033-dependency-scheduler.md)):
> migration 0017 installs the canonical §7.3 task lifecycle, `internal/scheduler`
> starts ready leaves and propagates `blocked` to descendants, and
> `goal submit` decomposes-and-schedules only when
> `execution.dag_decomposition` is enabled (default off, preserving the M1
> single-task path). **M6-T3** adds the §7.2 failure policy
> ([ADR-0034](docs/adr/0034-task-failure-policy.md)): bounded per-task
> retries, then `blocked` (propagated to descendants) with re-decomposition
> and HITL escalation behind nil-safe seams.

### 7.2 DAG Failure & Recovery Policy

| Failure Type | Policy |
|---|---|
| Leaf task fails after max retries | Mark as `blocked`. Attempt `alternative` persona re-decomposition. If still blocked, escalate to HITL. |
| Dependency task fails | Descendant tasks are marked `blocked` until dependency is resolved or user cancels. |
| Budget exhausted for a sub-DAG | Pause remaining tasks. Escalate to HITL for budget increase or scope reduction. |
| DAG decomposition itself fails | Retry with `main` persona (simpler decomposition). If still fails, ask user to refine the Goal. |

### 7.3 Task Object

```yaml
id: uuid
project_id: uuid
parent_task_id: optional
name: string
description: string
task_type: one_time | recurring | triggered
schedule: optional cron
trigger: optional event
capability: inferred per task
required_personas:
  - wide
  - main
  - security
  - tall
  - alternative
allowed_tools:
  - read_file
  - execute_code
  - run_tests
  - lint
  - fetch_url
  - search_web
  - query_memory
  - context_swap
  # git_operation is allowlisted but has no route; the Core commits directly.
acceptance_criteria:
  - criterion
budget:
  max_jobs: int
  max_llm_calls: int
  max_tokens: int
  max_wall_time: duration
dependencies:
  - task_ids
status: pending | ready | running | paused | blocked | completed | failed
```

---

## 8. Job Model & State Machine

A `Job` is one execution of a `Task` through the Dialectical Engine.

### 8.1 Job States

```text
queued
context_building
planning            # Dialectical Phase 1; explicit state so planning is observable and resumable
diverging
evaluating          # includes running_tests as a tracked sub-state of evaluation
reflecting
synthesizing
comparing
awaiting_approval
paused
completed
failed
cancelled
```

> **Note on `running_tests`:** test execution is part of the Evaluation phase (Phase 3). It is tracked as a sub-state of `evaluating` rather than a separate top-level state, so a crash during a test run resumes into `evaluating`, not an ambiguous intermediate state.
>
> **Note on `interrupted`:** `interrupted` is a recovery flag recorded on the Job (§8.3) after a crash or power loss — it is **not** a state-machine state. An interrupted job retains its last committed state and resumes from checkpoint per §23.6.

### 8.2 State Machine Rules

- State is serialized to SQLite after **every** transition.
- Transitions are atomic. If the Core crashes mid-transition, recovery resumes from the last committed state.
- `diverging` → `evaluating` is mandatory (no skipping evaluation).
- `evaluating` → `reflecting` only if no candidate passed (otherwise → `synthesizing`).
- `synthesizing` → `comparing` is mandatory.
- `comparing` → `completed` if winner is `new` or `previous`. Otherwise → `failed` or retry.
- Wall-time budgets are enforced **per phase** (see §29 `execution:`), not only per job — a single global timeout cannot fairly cover both a quick reflection and a full test-suite run in a Job Pod.

### 8.3 Job Object

```yaml
id: uuid
task_id: uuid
project_id: uuid
status: state
persona_plan: map
context_bundle_id: uuid
artifact_candidates:
  - artifact_ids
best_artifact_id: optional
evaluation_records:
  - evaluation_ids
correction_records:
  - correction_ids
hitl_requests:
  - request_ids
token_usage:
  prompt_tokens: int
  completion_tokens: int
  estimated_cost: optional
started_at: timestamp
finished_at: timestamp
error: optional
attempt: int                # task attempts so far (jobs.attempt)
recovery_flag: optional string  # "interrupted" after a crash; cleared on resume (§23.6)
```

> **Implementation note.** The Job record does not use a numeric
> `recovery_count`: recovery state is the `recovery_flag` annotation plus the
> job's `attempt` counter. There is no separate total-recoveries knob.

---

## 9. Artifact Model & Lifecycle

### 9.1 Artifact Types

| Type | Examples |
|---|---|
| `code` | Source files, tests, build scripts |
| `document` | Markdown, PDF, LaTeX, report |
| `proposal` | Plan, design, brainstorm result |
| `dataset` | CSV, JSON, SQLite export |
| `media` | Audio, video, image, rendered output |
| `evaluation` | Test report, comparison report |
| `configuration` | YAML, JSON, environment templates |

### 9.2 Artifact Fields

```yaml
id: uuid
job_id: uuid
project_id: uuid
type: artifact_type
path: workspace_path
version: integer
git_commit: optional
status: draft | candidate | accepted | rejected | quarantined
metadata: map
created_at: timestamp
```

### 9.3 Artifact Status Flow

```text
draft → candidate → accepted
                 → rejected → (feedback generated)
          → quarantined (security scan failure)
```

- `draft`: Generated by the Dialectical Engine during divergence.
- `candidate`: Passed initial evaluation, promoted for comparison.
- `accepted`: Won the comparison phase. Committed on an agent-created branch
  in an ephemeral worktree (the project's checked-out HEAD is never touched);
  the artifact record carries the commit SHA.
- `rejected`: Lost comparison or failed evaluation. Triggers `CorrectionRecord` if pattern is identifiable.
- `quarantined`: Failed security scan. Isolated and never accepted/exported.

---

## 10. Multidimensional Context Engine (MCE)

Athanor abandons simple 2D progressive summarization in favor of an N-Dimensional Context Gradient that balances **Lossless Division** and **Deterministic Compaction** to prevent information corruption while respecting hardware KV-cache limits.

### 10.1 Full-Fidelity Division (Lossless Swapping)

Critical artifacts (source code, test outputs, exact user constraints) are never summarized. They are structurally divided.

- **Division Engine:** Algorithmic. Splits by AST (Abstract Syntax Tree) boundaries for Go, Python, JavaScript/TypeScript, Rust, Java, Ruby, PHP, and Shell, or by structural headers for text/markdown. No LLM inference required. Zero information loss.
- **Active Chunk:** Loaded into the LLM context window.
- **Dormant Chunks:** Held intact in fast local storage (SQLite/RAM).
- **Dormant Index:** A table of contents provided to the LLM in the prompt. Contains chunk IDs, summaries (1-line), and metadata (file path, line range, type).
- **Context Swap (engine-executed):** The Core keeps one chunk active. When the assembled context exceeds the §10.4 pressure budget, the engine force-evicts the lowest-priority tier and may load a dormant chunk perfectly intact. The model cannot invoke the swap itself (ADR-0080); it sees the Active Chunk and the Dormant Index.
- **Repository working-set pack (P0):** for code jobs, the engine also retrieves
  a bounded set of ranked project chunk **bodies** and renders them in tier 3,
  after the active chunk (ADR-0083). The pack is full-fidelity, pinned, and hard
  capped by `context_engine.working_set_max_bytes` / `working_set_max_chunks`;
  it is retrieval, not a model tool call. `working_set_mode: auto` enables it
  for `code` only. A chunk that does not fit is skipped, never sliced.

### 10.2 The N-Dimensional Context Gradient

Memory objects are profiled across three axes to determine their treatment:

| Axis | Dimensions |
|---|---|
| **Epistemic Type** | `code`, `test_output`, `conversation`, `log`, `documentation` |
| **Temporal State** | `active` (current step), `recent` (current job), `episodic` (past jobs), `archival` |
| **Semantic Relevance** | `direct`, `tangential`, `dormant` (calculated dynamically per task via vector similarity) |

> **Implementation status (P1, ADR-0085).** The MCE retriever is now a prompt
> producer: project-scoped compacted memos are retrieved into tier 5
> (episodic), bounded by `context_engine.memory_search_top_k`, and audited as
> `memory_injected`. Chunk hits remain the Dormant Index / working-set
> producers. Retrieval is deterministic and model-free; the engine consumes the
> retriever directly, not through the model or a loopback HTTP call.

### 10.3 Treatment Matrix & Temperature Invariants

To prevent compaction corruption (hallucination, drift, paraphrasing), **all context manipulation operations strictly use Temperature 0.0**.

| Profile Combination | Treatment | Mechanism | Persona |
|---|---|---|---|
| `code` / `test_output` + `active/recent` | **Pure Division** | Algorithmic AST/structural splitting. Zero LLM inference. | N/A |
| `log` / `test_output` + `episodic` | **Deterministic Compaction** | Temp 0.0 LLM pass. Extracts exact error codes, stack traces, return values. Discards verbose noise. | `security` |
| `conversation` / `brainstorming` + `archival` | **Semantic Compaction** | Temp 0.0 LLM pass. Extracts explicit decisions, constraints, derived rules. Discards raw chat. | `security` |
| `documentation` + `episodic/archival` | **Semantic Compaction** | Temp 0.0 LLM pass. Extracts key facts, API signatures, architecture decisions. | `security` |

### 10.4 Real-Time KV Cache Monitoring

The MCE does not only manage context at job start — it monitors KV cache usage in real time during job execution.

**Monitoring Signals:**
- Token count in the active prompt (measured before each LLM call).
- Ollama-reported context usage (if available via API).
- Estimated KV cache pressure: `active_tokens / max_context`.

**Dynamic Triggers:**

| Condition | Action |
|---|---|
| `active_tokens > 85% of max_context` | The engine evicts the oldest non-pinned, non-critical chunk to Dormant and publishes it in the Dormant Index. The model cannot invoke `context_swap` itself (ADR-0080). |
| `active_tokens > 95% of max_context` | Force-evict lowest-priority tier to Dormant. Inject `Dormant Index` entry. LLM may swap back later. |
| Context floor violation (effective context < task minimum) | Pause job. Recommend smaller model or reduce task scope. Escalate to HITL. |

### 10.5 Context Assembly Priority

This ordering governs KV-cache budgeting and eviction only; prompt construction order is defined separately in §11.2.

When building a prompt for a new job or phase, the MCE fills the available KV cache via a priority queue:

1. **Static System & Security Constraints** (immutable, full fidelity, always loaded)
2. **Current Task & Acceptance Criteria** (full fidelity, always loaded)
3. **Active Code Division Chunk** (full fidelity, the primary working set)
4. **Relevant `CorrectionRecord`s** (Temp 0.0 compacted, injected by vector similarity to task)
5. **Episodic Context** (Temp 0.0 compacted, summaries of past jobs in this project)
6. **Dormant Index** (metadata only: chunk ID, 1-line summary, file path, line range)
7. **Evaluation Instructions & Strategy Notes** (phase-specific instructions: divergence, evaluation, reflection, synthesis; short lines from active StrategyInsights per §13.4)

If the assembled context exceeds the hardware limit, tiers are evicted strictly bottom-up (7 → 6 → 5 → 4) before any full-fidelity content (tiers 1–3) is touched.

> **Implementation status (F5).** Tier 6 (the Dormant Index) is populated by
> the job's own chunks **plus** ranked, bounded project-repository chunks
> ([ADR-0059](docs/adr/0059-automatic-working-set.md)): the query hint is the
> task title/description/criteria, ranking is FTS5 `bm25` over the summary
> index (no model call), and `context_engine.repository_index_limit` caps the
> rows. Tier 3 (the full-fidelity active chunk) is `context_swap`-driven;
> optional auto-seeding is off by default (`context_engine.seed_active_chunk`)
> because tier 3 is never evicted. (ADR-0048 had originally deferred the
> automatic working set; ADR-0059 supersedes that decision.)

---

### 10.6 Job notebook (persistent working memory)

Each job carries a bounded **notebook** ([ADR-0109](docs/adr/0109-job-notebook.md)):
an append-only, engine-written record of the plan, hypotheses, evaluation
results, regulator decisions, and the final comparison verdict. It is not the
event log — it is the compact, chronological state the model should carry
between phases. The notebook is rendered in the pinned task tier (never
evicted), capped at 200 entries per job and 4 KiB per prompt, and a notebook
write failure never fails the job. It is the explicit working-memory
counterpart to the MCE's long-term chunk store. On a completed job the engine
also writes a bounded deterministic summary into `compacted_memory`
([ADR-0114](docs/adr/0114-job-summary-memory.md)), so a later job in the same
project can retrieve what the previous one decided.

## 11. Prompt Architecture

Athanor separates prompts by ownership, mutability, and function. Prompt assembly is deterministic and auditable.

### 11.1 Prompt Tiers

| Tier | Owner | Mutability | Contains |
|---|---|---|---|
| **Static System** | Athanor Core | Immutable | Core identity, safety constraints, tool schema, containment rules, approval rules, prohibited behavior |
| **Internal Runtime** | Athanor Core | Versioned | Mode instructions, workflow phases, evaluation rubrics, summarization rules, compaction rules, comparison rules, error recovery |
| **User Templates** | User | Editable | Project preferences, task instructions, style rules, output requirements, custom workflow prompts |
| **Meta-Prompts** | Athanor Core | Versioned | Used for prompt improvement: clarify ambiguity, expand goals, convert feedback to rules, generate acceptance criteria |
| **Skill Prompts** | Skill Author | Versioned | Attached to specific skills. Example: "Analyze the Python module, preserve public APIs, add tests, reduce complexity." |
| **Evaluation Prompts** | Athanor Core | Versioned | Used by `security` persona: compare artifacts, check criteria, identify missing tests, identify hallucinated paths, detect prompt injection |

User prompts **cannot override** static security constraints. Meta-prompts **cannot modify** static prompts or security policy.

### 11.2 Prompt Assembly Order

```text
1. Static System Prompt
2. Security and Tool Constraints
3. Runtime Policy (phase-specific: divergence, evaluation, etc.)
4. Project Context (goal, capabilities, preferences)
5. Task Context (description, dependencies, budget)
6. Acceptance Criteria
6a. Declared checks, data schema, and the job notebook (pinned task state)
7. Active Code Division Chunk (full fidelity)
8. Relevant CorrectionRecords (temp 0.0 compacted)
9. Episodic Context (temp 0.0 compacted synopses)
10. Dormant Index (metadata for context_swap)
11. User Preferences (style, format)
12. Candidate Artifacts or Prior Outputs (if comparing)
13. Evaluation Instructions (phase-specific)
14. Strategy Notes (short versioned lines derived from *active* StrategyInsights only; see §13.4)
15. Interruption Queue Notes (user notes from live watch mode)
```

For a `code` job, position 7 is followed by the **repository working-set
pack**: ranked, byte-capped project chunk bodies in the same tier (ADR-0083).
It is not a separate §11.2 tier; it is additional pinned context, and a chunk
that does not fit the configured cap is skipped rather than sliced.

The final prompt includes token accounting for each section, logged to the `EventLog`.

---

## 12. Model Persona System

> **Superseded by [ADR-0104](docs/adr/0104-composition-space-not-personas.md).**
> The measured model **pool** and the Athanor-ranked **roster** are now the
> primary model system. The five roles below survive as named presets that
> expand into requirements over the pool; no new code path should depend on a
> role name. Selection is scoped (user, computer, project, job) and updated by
> grounded outcomes. Read the rest of this section as the compatibility preset
> definition, not as the selection ontology.

Athanor does not refer to a single default model. It assigns models to functional roles, each with distinct context targets, temperatures, and responsibilities.

### 12.1 Persona Definitions

| Persona | Purpose | Typical Properties | MCE Role |
|---|---|---|---|
| `wide` | Large-context ingestion, RAG, repository reading, Daydreaming exploration | Small model, high context (64k–128k), moderate temp (0.7) | Reads dormant chunks, indexes repositories, generates 1-line summaries for Dormant Index |
| `tall` | Hard reasoning, DAG decomposition, architecture, complex code synthesis | Large model, constrained context (8k–16k), low temp (0.2) | Primary consumer of Active Chunks via `context_swap` |
| `main` | General execution, boilerplate, normal implementation, reflection | Balanced model and context (32k), moderate temp (0.4) | Standard context usage, benefits from Dormant Index |
| `security` | Validation, judging, filtering, syntax checking, **all compaction operations** | Small, fast, strictly Temp 0.0 | Runs Deterministic and Semantic Compaction. Generates `EvaluationRecord`s. |
| `alternative` | Second perspective, orthogonal generation, divergence | Different architecture family from Main/Tall, high temp (0.8) | Standard context usage, may request `context_swap` for alternative approaches |

### 12.2 Example Persona Configuration

```yaml
personas:
  wide:
    model: "qwen2.5:7b"
    context_target: 65536
    temperature: 0.7
  tall:
    model: "qwen2.5-coder:32b"
    context_target: 16384
    temperature: 0.2
  main:
    model: "mistral-nemo:12b"
    context_target: 32768
    temperature: 0.4
  security:
    model: "phi3:3.8b"
    context_target: 8192
    temperature: 0.0
  alternative:
    model: "llama3.1:8b"
    context_target: 32768
    temperature: 0.8
```

### 12.3 Hardware-Adaptive Context Calculation

Ollama sets context at model load time. Core calculates available context before requesting a load:

```text
max_context = (available_memory - model_size - overhead - buffer) / kv_cost_per_token
effective_context = min(max_context, model_architecture_maximum, persona_context_target)
```

> **macOS:** `available_memory` is budgeted against the podman machine VM limits, not raw host RAM.
>
> **Discrete GPU (Linux):** the full-speed budget is VRAM minus a display
> reserve, not host RAM. A model larger than that can offload to system RAM,
> but the UI reports the spill rather than calling it a fit (ADR-0107). Apple
> Silicon's GPU is unified with host memory and keeps the host budget. An NPU
> is inventory-only until an inference backend schedules onto it.

If `effective_context < task_context_minimum`:

1. Try another persona.
2. Recommend a smaller model with larger context.
3. Reduce task scope explicitly.
4. Escalate to HITL if quality may be compromised.

**Never silently reduce context below the required floor.**

### 12.4 Performance Guarding

| Signal | Action |
|---|---|
| Inference latency significantly above average | Notify user, suggest smaller model |
| RAM pressure above 85% | Pause background/Daydreaming jobs |
| RAM pressure above 95% | Save state, pause all jobs |
| Battery below threshold | Pause jobs, flush state |
| Thermal throttling | Throttle / pause background work (job concurrency is fixed at 1, ADR-0072) |
| System sleep | Flush state and pause gracefully |
| System wake | Resume from checkpoint |

### 12.5 Model Lifecycle

- Load models when needed.
- Reload when context target changes.
- Avoid rapid reload loops (debounce).
- Allow Ollama to unload idle models.
- Prefer reusing already-loaded models for repeated jobs.
- **One resident model at a time.** A cross-family role (e.g. a judge from a
  different lineage than the generator) is served by *swapping* models at a
  phase boundary, not by co-residing both. Residency is bounded by Ollama's
  server setting `OLLAMA_MAX_LOADED_MODELS=1` (with
  `OLLAMA_NUM_PARALLEL=1`); the Core can *verify* residency (the probe reads
  `/api/ps`) but cannot set that server variable, so it is an operator
  precondition. The alternative — co-residency — would force both models to
  fit on the machine and shrink each model's usable context, which is the
  opposite of what a local-first deployment wants. Per-phase wall-time
  budgets must therefore account for a possible cold load.

### 12.6 Context Floors vs. Persona Targets

Archetype context floors (`context_engine.*_floor`, §29) and persona context targets can disagree — e.g., `coding_floor` is 32768 while `tall` targets 16384. Resolution rules:

- Floors are **role-scoped working-set requirements**, not per-task constants. They bind to the personas whose phases consume full-fidelity content chunks: `main` and `alternative` (generation), `security` (evaluation/compaction over large outputs), and `wide` (ingestion).
- `tall` is deliberately exempt during **Planning and DAG Decomposition phases only**. Those phases operate on task descriptions, acceptance criteria, and Dormant Index metadata — not raw code chunks — so `tall`'s constrained target (8k–16k) does not violate the floor. If planning requires source insight beyond `tall`'s target, ingestion is delegated to `wide` (division + indexing) and `tall` pulls distilled chunks via `context_swap`.
- Feasibility is therefore checked per **(persona, phase)** pair: `required_context = max(persona_context_target, role_applicable_floor)`. Context is never silently reduced below either bound; violations follow the §12.3 escalation path.

> Rationale and rejected alternatives: `docs/adr/0002-context-floor-semantics.md`.

---

## 13. The Dialectical Execution Engine

Complex tasks are solved via a multi-phase, multi-temperature state machine.

**Temperature precedence:** where a phase pins a temperature, the phase value overrides the persona's configured default (the persona default applies only when a phase leaves temperature open). An attached ExplorationPath stage overrides both. The resolved temperature for every LLM call is written to the `EventLog`. Phase temperatures below are stated as ranges; when a persona's configured default falls outside the range for that phase, the phase value wins.

### 13.1 Phase Definitions

#### Phase 1: Planning
- **Temperature:** Low (0.2). **Persona:** `tall` or `main`.
- Read task, project documents, acceptance criteria. Identify missing information. Propose implementation plan, tests, and documentation updates.

#### Phase 2: Divergence
- **Temperature:** High (0.7–1.1). **Personas:** `main`, `tall`, or `alternative`.
- Generate multiple candidate plans or implementations. Encourage different approaches. Avoid premature convergence.
- Default candidates: 3. For hard tasks: up to 10.

#### Phase 3: Evaluation
- **Temperature:** Zero (0.0). **Persona:** `security`.
- Check against acceptance criteria. Run tests in Job Pod. Run linters. Validate file paths and tool output. Compare candidates. Identify failures. Rank candidates.
- **Rule:** This phase is maximally deterministic.

#### Phase 4: Reflection
- **Temperature:** Moderate to high (0.6–0.8). **Persona:** `main`, `tall`, or `alternative`.
- Analyze why candidates failed. Identify missing constraints. Propose improvements and hybrid approaches. Ask whether a better method exists.

#### Phase 5: Synthesis
- **Temperature:** Low (0.2). **Persona:** `tall` or `main`.
- Produce final artifact with tests, documentation, change summary, and known limitations.

#### Phase 6: Comparison
- **Temperature:** Zero (0.0). **Persona:** `security`.
- Compare final artifact with previous best using acceptance criteria, test results, and the evaluation rubric.
- Output (structured JSON):

```json
{
  "winner": "new|previous|none",
  "confidence": 0.0,
  "reasons": [],
  "missing_requirements": []
}
```

#### Phase 7: Commit or Escalate
- **If accepted:** Write artifact to workspace. Create Git branch. Create atomic commit. Mark artifact as `accepted`. Request approval for external actions if needed.
- **If not accepted:** Store evaluation. Retry if budget remains. Otherwise escalate to HITL.
- **Quality is monotonic over compute:** synthesis starts from the best-scoring candidate when none passed, and a final hard-verifier failure falls back to a candidate that passed or scored better. Extra compute may buy equal quality at higher cost; it may not buy worse quality ([ADR-0117](docs/adr/0117-quality-monotonicity.md)).
- **One-shot first:** with `execution.policy.one_shot_first`, a job's first divergence cycle generates one candidate; if it fails, the next cycle escalates to the full candidate count ([ADR-0118](docs/adr/0118-one-shot-first.md)). The benchmark exposes this as the `cascade` arm.

### 13.2 Exploration Paths

An `ExplorationPath` is a user-definable sequence of prompt and temperature stages that overrides the default Dialectical phases.

```yaml
id: uuid
name: string
description: string
stages:
  - name: divergence
    persona: alternative
    temperature: 1.1
    prompt_template: template_id
    max_tokens: int
  - name: evaluation
    persona: security
    temperature: 0.0
    prompt_template: template_id
    max_tokens: int
  - name: reflection
    persona: main
    temperature: 0.8
    prompt_template: template_id
    max_tokens: int
  - name: synthesis
    persona: tall
    temperature: 0.2
    prompt_template: template_id
    max_tokens: int
```

Exploration paths can be attached to projects or tasks, enabling custom workflows like "brainstorm-heavy" or "security-paranoid" modes.

### 13.3 Strategy Profiles & Outcome Records

Every job implicitly exercises a **strategy**: which personas ran which phases, at what temperatures, with which prompt templates, generating how many candidates, against what kind of task. Athanor records this explicitly so outcomes can accumulate into statistical evidence.

This system is deliberately **separate from the Feedback System (§18)**:

| | Feedback System (§18) | Strategy Analysis (§13.4) |
|---|---|---|
| Source | Human rejections/corrections and per-artifact failures | Aggregate outcomes across many jobs |
| Signal | Prescriptive — "do not do X in this artifact" | Descriptive — "approach Y is accepted 2× more often on code tasks" |
| Unit | `CorrectionRecord`, tied to an artifact | `StrategyInsight`, tied to a process pattern |
| Application | Injected directly into prompts (assembly position 8) | Advisory: biases defaults, ranks templates, proposes changes |

**StrategyProfile** — captured deterministically at job start from the persona plan (zero inference):

```yaml
id: uuid
job_id: uuid
project_id: uuid
capability: code
exploration_path_id: optional
signature:
  - phase: diverging
    persona: alternative
    temperature: 0.9
    prompt_template: template_id
    candidates: 3
  # ...one entry per executed phase
task_features:
  task_type: implementation | refactor | test_writing | research | brainstorm
  difficulty_hint: from planning phase
```

**StrategyOutcome** — captured at job end, immutable once written:

```yaml
id: uuid
job_id: uuid
strategy_profile_id: uuid
result: accepted_new | accepted_previous | rejected | failed | cancelled
score: float
evaluator_confidence: float
retries: int
reflection_loops: int
token_cost: int
wall_time: duration
```

Both records are written transactionally with the corresponding state transitions and retained indefinitely — they are small, and they are the dataset everything in §13.4 learns from.

> **Implementation status (M6-T10).** Capture is live
> ([ADR-0040](docs/adr/0040-strategy-capture.md)): migration 0021 adds
> `strategy_profiles`/`strategy_outcomes`/`strategy_insights`;
> `internal/strategy` writes an idempotent profile at job start (derived from
> the phase → persona plan, zero inference) and an immutable outcome at
> terminal state, with a boot backfill for legacy jobs. The records are
> written immediately after their transition rather than inside the job
> repository's transaction (ADR-0040 §4). §13.4 aggregation is M6-T11.

### 13.4 Strategy Analysis Engine

Aggregation is **deterministic** (grouping/ranking over `StrategyOutcome`s), run offline — primarily as the Daydreaming *Strategy Mining* action (§17.1). An optional Temp 0.0 `security` pass phrases detected patterns; it never invents numbers.

**Detection.** Outcomes are grouped by signature features (and feature pairs) within a scope (project or global), compared against the baseline for the same capability/task mix:

```text
insight_candidate if
  cohort_jobs >= min_cohort_size
  AND |accept_rate - baseline_accept_rate| >= min_accept_rate_delta
  AND evaluator_confidence delta is directionally consistent
  AND no larger containing cohort contradicts it
```

*Winning*: higher accept rate and/or score — or equal quality at meaningfully lower retries/token cost. *Losing*: correlated with rejection, failure, loop alarms, or high retry counts. Losing insights are at least as valuable as winning ones; they justify earlier escalation and tighter budgets.

**StrategyInsight object:**

```yaml
id: uuid
scope: project | global
polarity: winning | losing
pattern:
  feature: diverging.persona
  value: alternative
  context: capability=code
evidence:
  cohort_jobs: int
  accept_rate: float
  baseline_accept_rate: float
  median_score: float
  median_retries: int
  median_token_cost: int
statement: "Divergence led by 'alternative' doubled acceptance on code tasks."
status: proposed | active | muted | retired
created_at: timestamp
updated_at: timestamp
```

**Lifecycle:** `proposed` (mined; inert) → `active` (promoted via HITL confirmation, §20.1) → `muted` (user-suppressed; evidence kept) or `retired` (contradicted by newer evidence or expired). Auto-promotion of conservative insights is possible via configuration but defaults off.

**Application channels** (rivers, never mountains):

1. **Persona-plan defaults.** Active insights deterministically bias default persona/temperature selection for matching tasks; every bias application is logged to the `EventLog`.
2. **Template ranking.** Preferred prompt templates are ordered by insight evidence within each phase.
3. **ExplorationPath proposals.** Recurring winning signatures surface as draft `ExplorationPath` proposals for user review.
4. **Strategy notes in prompts.** A short, versioned runtime-tier line derived only from *active* insights (e.g., "on similar tasks, divergence led by `alternative` was accepted twice as often"), included in token accounting (assembly position 14).
5. **Learned candidate count.** A data-gated UCB selector over observed candidate-count arms ([ADR-0110](docs/adr/0110-learned-candidate-selection.md)); it is a no-op until an arm reaches eight samples, applies only on a first attempt, and is audited.

**Guardrails:**
- Insights never modify static prompts, security policy, or evaluation rubrics — attempts trip the `drift` alarm (§22.3).
- Aggregation math is pure and unit-tested; the LLM only phrases results, at Temp 0.0.
- Every insight carries its evidence inline; the UI shows cohort size and deltas so users can judge for themselves.
- All computation is local. Nothing leaves the machine.

> **Implementation status (M6-T11).** The analysis engine is live
> ([ADR-0041](docs/adr/0041-strategy-analysis.md)): `strategy.Mine` groups
> outcomes into cohorts deterministically and applies the cohort floor,
> accept-rate delta, and confidence-consistency thresholds; proposed insights
> are inert (`ActiveStatements` returns active only, in the prompt at §11.2
> §14), and promotion is HITL-gated (`auto_promote` default off). Persona-plan
> bias is live (F4-T7, below); template ranking and ExplorationPath proposals
> remain future channels.
>
> **Implementation status (F4).** Adaptive judgment and verification are live
> ([ADR-0044](docs/adr/0044-compute-policy-seam.md)–[ADR-0048](docs/adr/0048-reduce-and-complete.md)).
> A pure `internal/policy` seam resolves each job's compute and model routing;
> `internal/verify` decides acceptance deterministically where a parser can
> (code tests/lint; text/document structure) with the LLM judge as a
> cross-family tiebreaker, quorum, and a reward-hacking guard that resolves a
> judge/verifier contradiction to the verifier (ADR-0045/0046). Divergence
> cycles across personas with a bounded Jaccard re-roll, and a quality tie can
> break toward the cheaper artifact (ADR-0047). Active winning insights bias
> the divergence persona (`policy_biased_from_insight`), and security-failure
> cycles fail fast. The MCE automatic working set was scoped to the tool path
> under ADR-0048 and is now widened by **F5** ([ADR-0059](docs/adr/0059-automatic-working-set.md)):
> the Dormant Index (tier 6) unions ranked, bounded project-repository chunks,
> so repository context reaches a normal job's prompt and is one
> `context_swap` away.

> **Process scorecard (ADR-0119).** At terminal state the engine writes one
> deterministic `process_eval` audit row: one-shot sufficient, escalated,
> rescued, wasted compute, or quality regression. It is derived from the event
> log, proposal artifacts, and evaluation records; it does not change
> acceptance. It is the runtime self-evaluation the selection layer uses to
> learn **when** the loop was worth its cost.

---

## 14. Coding Workflow

For code projects, Athanor defaults to test-driven execution.

```text
1. Read repository structure (wide persona).
2. Read documentation (wide persona).
3. Read acceptance criteria.
4. Generate or refine tests (tall persona, planning phase).
5. Generate implementation candidates (main/alternative, divergence phase).
6. Run tests in Job Pod (security persona, evaluation phase).
7. Run linters and formatters.
8. Compare results (security persona, comparison phase).
9. Update documentation (main persona, synthesis phase).
10. Create Git commit on agent-created branch.
11. Request approval for push if required.
```

**Required coding artifacts:** source changes · tests · test results (`EvaluationRecord`) · documentation updates · change summary · Git commit metadata.

**Coding context rules:**
- Use `wide` for repository ingestion and Dormant Index generation.
- Use `main` for normal implementation; `tall` for complex modules.
- Use `security` for evaluation and all compaction.
- Use `alternative` for second opinions on architecture.

---

## 15. Brainstorming Workflow

For exploratory work, Athanor generates and evaluates ideas without immediately writing code.

```text
1. Expand goal into questions and assumptions (tall persona).
2. Generate multiple directions (alternative persona, high temp).
3. Apply constraints (security persona, temp 0.0).
4. Score ideas against project goals (security persona, temp 0.0).
5. Select strongest ideas (main persona, reflection).
6. Produce proposal artifact (tall persona, low temp).
```

Output artifact:

```yaml
title: string
summary: string
assumptions:
  - assumption
questions:
  - question
options:
  - name: string
    description: string
    strengths: []
    weaknesses: []
    risks: []
recommendation: string
next_tasks:
  - task_definition
```

**Implementation (0.0.x):** `internal/discovery` implements the portfolio
contract. It is deliberately **not** the dialectical loop: the loop's
divergence/evaluation phases choose one winner, while discovery preserves many
distinct options for a human to choose. The operator briefs the project
(limits, sources, success), Athanor generates a scored portfolio through the
`tall` persona, the operator selects a direction, and approval creates the
dependency-ordered plan. After selection, `internal/planning` can ask the model
for three reviewable 30-day plans and the operator chooses one before approval;
the deterministic plan remains the fallback
([ADR-0097](docs/adr/0097-ai-plan-candidates.md)). See
[ADR-0094](docs/adr/0094-project-discovery-portfolio.md).

---

## 16. Research Workflow

Research tasks use the Gateway and Internet Gated Reader by default.

```text
1. Define research question.
2. Retrieve allowed sources (via Gateway, allowlist enforced).
3. Extract readable content (Reader Mode: HTTP fetch → readability → sanitize → markdown).
4. Summarize with citations (security persona, temp 0.0).
5. Identify contradictions (main persona, reflection).
6. Produce report artifact (tall persona, synthesis).
```

**Rules:**
- No JavaScript-heavy browsing by default.
- Reader Mode first. Zero JS execution.
- Browser Mode only with explicit HITL approval, in an isolated Job Pod.
- All retrieved documents pass through the Scanner (prompt-injection heuristics, malware scan).
- Source URLs and retrieval timestamps are stored in the `EventLog`.
- Default network policy: `deny`. Allowlist must be explicitly configured.

---

## 17. Daydreaming Engine (Idle-State Execution)

When the job queue is empty, the system is idle, and AC power is present, Athanor enters Daydream Mode, spawning low-priority background jobs.

### 17.1 Daydreaming Actions

| Action | Persona | Description |
|---|---|---|
| **Memory Consolidation** | `security` (temp 0.0) | Run Deterministic and Semantic Compaction on `episodic` and `archival` memory. Generate synopses. Update Dormant Index. |
| **Repository Exploration** | `wide` | Read repository files not yet indexed. Update vector embeddings in SQLite (sqlite-vec). Generate 1-line summaries for Dormant Index entries. |
| **Skill Refinement** | `main` | Review past `CorrectionRecord`s. Attempt to write new Python skills or update prompt templates to prevent past failures. **Must pass security scan. Must not modify static prompts.** |
| **Proactive Documentation** | `main` | Scan for undocumented functions (missing docstrings, missing README sections). Generate draft markdown documentation artifacts for user review. |
| **Feedback Review** | `security` (temp 0.0) | Analyze patterns in rejections and failures. Propose new global `CorrectionRecord`s derived from repeated project-level corrections. |
| **Strategy Mining** | `security` (temp 0.0) | Run deterministic aggregation over `StrategyOutcome`s (§13.4). Detect winning/losing patterns; create proposed `StrategyInsight`s. Read-only over history; produces proposals only. |

> **Implementation status (M5-T8 / M7-T2).** Five of the six actions are
> live in `cmd/athanor/daydream.go` ([ADR-0052](docs/adr/0052-daydream-engine.md)):
> **Memory Consolidation** (ADR-0025 §6), **Repository Exploration**
> (M5-T8, ADR-0028 §6), **Proactive Documentation** (a draft README for a
> repository-backed project with none), **Feedback Review** (a global
> correction from a project rule recurring across projects,
> `corrections.SourceFeedbackReview`), and **Strategy Mining** (the
> deterministic §13.4 pass). The §17.3 `DaydreamLog` is persisted
> (`migration 0022`, `internal/daydream`), and the OS AC/battery watcher
> landed in M7-T1 (ADR-0051). **Skill Refinement** remains deferred with the
> skills runtime (ROADMAP §7). The native `sqlite-vec` accelerator the row
> names is still deferred (ADR-0026 §2); embeddings are BLOBs behind the
> `VectorIndex` seam.

### 17.2 Daydreaming Constraints

- Daydreaming jobs run at lowest priority. Yield immediately if user becomes active or a real job is queued.
- Budget-limited: max 2 concurrent, max 30 minutes wall time each.
- Daydreaming jobs **cannot** create Git commits, push to remotes, or modify accepted artifacts.
- Daydreaming output is always `draft` status, requiring user review to promote.
- Disabled on battery power.

### 17.3 Daydream Log

```yaml
id: uuid
started_at: timestamp
finished_at: timestamp
action: memory_consolidation | repo_exploration | skill_refinement | proactive_documentation | feedback_review | strategy_mining
persona_used: persona
artifacts_produced:
  - artifact_ids (all draft status)
corrections_proposed:
  - correction_ids
insights_proposed:
  - strategy_insight_ids
memory_compacted:
  chunks_processed: int
  tokens_saved: int
dormant_index_entries_added: int
```

---

## 18. Feedback System

Feedback and strategy analysis (§13.4) are the twin mechanisms for self-improvement: this section captures **prescriptive** lessons about artifacts (mostly from humans); §13.4 mines **statistical** lessons about process (mostly from aggregate outcomes).

### 18.1 Feedback Sources

- User rejection of an artifact.
- User explicit correction.
- Test failure.
- Evaluator failure (`security` persona comparison).
- Security scan failure.
- Runtime error in Job Pod.
- Repeated loop detection (same tool call repeated N times).
- Budget exhaustion.
- Hallucinated path detection (referenced file does not exist).

### 18.2 CorrectionRecord Object

```json
{
  "id": "uuid",
  "project_id": "uuid or null",
  "job_id": "uuid or null",
  "artifact_id": "uuid or null",
  "scope": "project|global",
  "category": "architecture|style|testing|security|performance|tooling|documentation|other",
  "severity": "low|medium|high|critical",
  "user_feedback": "Do not use global state here.",
  "derived_rule": "Prefer explicit dependency injection over global state.",
  "applied_count": 0,
  "created_at": "timestamp",
  "updated_at": "timestamp"
}
```

### 18.3 Feedback Injection Rules

- High-severity corrections are injected before low-severity corrections.
- Project-scoped corrections outrank global corrections when relevant.
- Corrections are retrieved by vector similarity to the current task description.
- Corrections are summarized to reduce token usage (Temp 0.0, `security` persona).
- Users can mute, edit, promote, or delete corrections via the UI.

### 18.4 Mandatory Rejection Feedback

When a user rejects an artifact, the UI requires: category, severity, reason, desired behavior, and scope (project or global). This is fast but structured, ensuring every rejection produces a usable `CorrectionRecord`.

> **Implementation status (M6-T6; 2026-11-05).** The capture layer is live
> ([ADR-0037](docs/adr/0037-correction-records.md)): migration 0019 adds the
> §18.2 `artifact_id`/`scope`/`user_feedback` fields; `internal/corrections`
> maps all nine §18.1 sources and enforces the §18.4 form; the engine reports
> phase failures as `runtime_error`, evaluation rejections as
> `test_failure`/`security_scan`/`evaluator_failure`, comparison rejections as
> `evaluator_failure`, and regulator loop/budget stops as
> `loop_detection`/`budget_exhaustion` ([ADR-0100](docs/adr/0100-acceptance-and-feedback-evidence.md)).
> The `hallucinated_path` source still needs a path detector; it is not claimed.
> **Injection into prompt assembly is live (M6-T7,
> [ADR-0038](docs/adr/0038-feedback-injection.md))**: active corrections are
> ranked severity → scope → recency and rendered at §11.2 position 8 / tier 4,
> with a `corrections_injected` audit row and applied counts.

---

## 19. Evaluation System

The evaluator's main job is not to decide whether something is good in isolation, but whether it is **better than the alternative**.

### 19.1 Evaluation Inputs

Acceptance criteria · test results · linter results · documentation completeness · runtime errors · token cost · security scan results · prior user corrections · candidate artifacts.

### 19.2 Evaluation Output

```json
{
  "artifact_id": "uuid",
  "compared_against": "uuid or null",
  "score": 0.0,
  "passed_tests": true,
  "failed_tests": [],
  "missing_criteria": [],
  "security_issues": [],
  "style_issues": [],
  "better_than_previous": true,
  "confidence": 0.0,
  "summary": "string"
}
```

### 19.3 Comparison Rule

A new artifact becomes the best artifact only if:

```text
tests_pass_better_or_equal
AND acceptance_criteria_improve_or_equal
AND no_new_security_issue
AND evaluator_confidence > threshold
```

Where `threshold` is `execution.min_judge_confidence` in the configuration reference (§29).

> **Implementation status (F4; 2026-11-05).** Evaluation is verification-first
> ([ADR-0045](docs/adr/0045-verification-first-selection.md)): per-capability
> deterministic verifiers run first, the LLM judge is a tiebreaker, and the
> deciding judge must come from a different model **family** than the
> generator. `execution.policy.judge_mode` selects the path and now defaults to
> `verifier` ([ADR-0062](docs/adr/0062-verifier-first-acceptance.md)). A
> verifier pass at or above the previous accepted score is decisive; when no
> cross-family judge is available, the deterministic pass is accepted with an
> audited mismatch instead of silently rejecting every follow-up task
> ([ADR-0100](docs/adr/0100-acceptance-and-feedback-evidence.md)). The judge is
> additionally bounded by quorum (`judge_count`) and a reward-hacking guard
> that resolves a judge/verifier contradiction to the verifier
> ([ADR-0046](docs/adr/0046-judge-protocol.md)). An opt-in **pairwise judge**
> runs the comparison in both A/B orders and accepts only an agreed verdict;
> disagreement is audited as `judge_position_bias` and falls back to the
> pointwise path ([ADR-0111](docs/adr/0111-pairwise-judge.md)). The F4-T6 cost tie-break runs
> only when the final artifact has no hard-verifier failure, uses the final
> artifact's own record, and requires a known previous score; a cheaper failed
> candidate can never be accepted. Because the M3-T7 probe found the confidence
> signal degenerate (≈0.99 constant), `min_judge_confidence` is documented as
> non-discriminative; deterministic verification is the load-bearing
> acceptance safety.

---

## 20. Human-in-the-Loop (HITL) System

HITL is not a report. It is a live queue.

### 20.1 HITL Request Types

Approve external domain access · remote Git push · package installation · destructive operation · cloud inference usage · high compute budget · Browser Mode · resolve ambiguity (provide missing context) · provide missing credential through broker · accept or reject artifact · confirm project-scope correction · confirm global correction · activate strategy insight · mute strategy insight.

### 20.2 HITL Request Object

```yaml
id: uuid
job_id: uuid
task_id: uuid
project_id: optional
type: approval_type
severity: low | medium | high | critical
summary: string
details: string
actions:
  - approve
  - reject
  - modify
  - defer
created_at: timestamp
expires_at: optional
```

### 20.3 Live Watch Mode

The UI allows users to watch a job in real time:

- Token stream (live LLM output).
- Collapsible phase tree (current Dialectical phase highlighted).
- Tool call log (every `Action` logged with input/output).
- Test output (live from Job Pod).
- Artifact candidates (draft and candidate versions viewable).
- Evaluation scores (live `EvaluationRecord` updates).
- Pending approvals (HITL queue inline).
- Pause / Stop / Retry controls.
- Interruption Queue (add notes).

### 20.4 Interruption Queue

Users should not interrupt generation mid-token (this corrupts the context). Instead, user notes enter an `InterruptionQueue` and are injected at the next safe point:

- Next Dialectical phase transition.
- Next evaluation loop.
- Next context assembly.
- Next retry.

The `EventLog` records every injection.

> **Implementation status (M6-T4).** The §20 queue is live
> ([ADR-0035](docs/adr/0035-hitl-queue.md)): `internal/hitl` persists
> requests, `awaiting_approval` is a resumable state, and
> `GET /hitl` / `POST /hitl/{id}/decision` plus
> `athanor hitl list|approve|reject|defer` drive decisions. Approve resumes a
> job to the state it left; reject and expiry fail it (expiry denies by
> default). A `clarification` request is model-initiated: planning/reflection
> can emit a `QUESTION:` line, the job parks, and the approved answer is
> written to the notebook *before* resume ([ADR-0112](docs/adr/0112-hitl-clarification.md)).
> The scheduler's `Escalator` files a `task_escalation` request for
> an exhausted task. The **Interruption Queue** (§20.4) and the Web UI
> (§27) that will surface the queue are M6-T8; the first job-linked caller is
> M6-T5's `git_push`.

---

## 21. Security Architecture

### 21.1 Rootless Podman

All Athanor containers run rootless. No privileged containers by default.

### 21.2 Job Pod Hardening

```text
--read-only-rootfs
--cap-drop=all
--security-opt=no-new-privileges
--security-opt=seccomp=<profile>
--tmpfs /tmp:rw,noexec,nosuid,nodev,size=256m
--memory=<limit>
--cpus=<limit>
--pids-limit=<limit>
--network=none (default) or restricted internal
```

### 21.3 File Airlock

All files entering or leaving agent-managed workspaces pass through the Scanner.

> **Containment scope (ADR-0029).** Path containment via `internal/airlock/paths`
> applies to every *externally-influenced* path (ingress filenames, indexed
> repository-relative paths, the export tree) and opens them with `O_NOFOLLOW`.
> Internal, operator-controlled paths (config, state, artifacts, logs, backups,
> tokens) are exempt because they derive from operator configuration or
> server-generated IDs, not untrusted input.

**Ingress rules:**
- Resolve symlinks (reject if they escape workspace).
- Validate root paths.
- Copy content only (no metadata that could be malicious).
- Reject suspicious file types (executables, device files, setuid/setgid).
- Scan archives (zip bombs, path traversal).
- Scan for malware (ClamAV).
- Scan for prompt-injection patterns (YARA + security model).
- Quarantine failures.

**Egress rules:**
- Use `lstat` semantics (reject symlinks).
- Reject device files.
- Reject setuid/setgid files.
- Reject unexpected executables.
- Scan before export.

### 21.4 Prompt Injection Scanning

The Scanner inspects: uploaded documents (inbox), retrieved web content (from Gateway), user-imported prompts, skill manifests, plugin metadata.

**Detection methods:**
- Heuristic rules (known injection patterns) — the always-on layer.
- Optional YARA and ClamAV adapters when their binaries are installed.
- Quarantine on uncertainty.

> **Implementation status.** The semantic security-persona classifier is a
> planned layer, not a shipped one. The current scanner set is the regex
> heuristic plus the optional YARA/ClamAV adapters; the gateway's Reader Mode
> and the inbox both run it. Do not describe the classifier as active.

### 21.5 Internet Gated Reader (Network Gateway)

All external HTTP traffic goes through the Gateway.

**Gateway responsibilities:**
- Domain allowlist enforcement.
- Rate limiting.
- Request logging.
- Header sanitization (strip cookies, auth tokens, PII).
- Response size limits.
- Reader Mode extraction (HTTP fetch → readability → sanitize → markdown).
- Cloud inference mediation (if enabled; injects credentials into approved outbound requests only).

**Default network policy:**

```yaml
network:
  default_policy: deny
  allow_list: []
  rate_limit_per_minute: 30
  max_response_bytes: 10485760
```

### 21.6 Browser Mode (Restricted)

Browser Mode is optional and requires explicit HITL approval.

- Runs **only** inside an isolated Job Pod with `--network=none` except for a proxied connection to the Gateway.
- Use cases: JavaScript-required pages, authenticated flows under user supervision.
- Time-limited. Automatically terminated after timeout.

### 21.7 Credential Handling

Credentials are **never** passed directly into Job Pods as raw environment variables.

**Preferred model:**
- Credential broker on Core or host.
- Gateway injects credentials into approved outbound requests only.
- Job Pod never sees the secret.

### 21.8 UI & API Access

The UI binds to localhost only. For headless/remote access, use SSH port forwarding rather than exposing a network listener. The Core internal API (used by Job Pods) authenticates via per-job ephemeral tokens as described in §3.2.

---

## 22. Kill Switch and Alarms

### 22.1 Kill Switch

A persistent stop control must be available (UI button + CLI command).

**Actions:**
- Stop all Job Pods.
- Cancel active inference calls.
- Cancel pending fetches.
- Persist current state to SQLite.
- Enter frozen mode (no new jobs, no Daydreaming).

### 22.2 Exiting Frozen Mode

Frozen mode never lifts automatically. Unfreezing requires explicit user acknowledgment through the UI or CLI (`athanor unfreeze`), which records the acknowledgment and reason in the `EventLog`. On unfreeze, interrupted jobs resume from their last committed checkpoints.

### 22.3 Alarm Categories

| Alarm | Meaning | Default Level |
|---|---|---|
| `loop` | Same tool call or output repeats N times | `alert` |
| `resource` | Memory, CPU, disk, or token budget exceeded | `alert` |
| `security` | Suspicious file, prompt, or network behavior | `critical` |
| `quality` | High rejection rate (>50% of last 10 jobs) | `warning` |
| `stuck` | No progress for configured duration | `alert` |
| `hallucination` | Referenced files, symbols, or sources do not exist | `warning` |
| `budget` | Token or cost budget exceeded | `alert` |
| `self_modification` | Attempt to modify protected system components | `critical` |
| `drift` | Attempt to modify static security constraints | `critical` |

**Alarm levels:**
- `notice`: Logged, no action.
- `warning`: Logged, UI notification.
- `alert`: Pauses current job.
- `critical`: Freezes entire system, requests user intervention.

---

> **Implementation status (M7-T3).** The §22.3 model is live
> ([ADR-0053](docs/adr/0053-alarms.md)): `internal/alarms` persists alarms
> (migration 0023), a pure `Detect` covers all nine categories, and the
> `StoreLoader`-backed monitor evaluates them on a one-minute poll. A
> `critical` alarm freezes the system through the §22.1 kill switch.
> `GET /alarms` and `athanor alarms [-resolve <id>]` expose the queue.
> `self_modification`/`drift` are raise-ready from audit events; the guards
> that emit those events are future work (static prompts are compiled in).

## 23. State, Persistence, and Recovery

### 23.1 SQLite Configuration

```sql
PRAGMA journal_mode=WAL;
PRAGMA synchronous=NORMAL;
PRAGMA busy_timeout=5000;
PRAGMA foreign_keys=ON;
```

> **Pool shape (ADR-0125).** Writes use one connection with
> `_txlock=immediate`; reads use a separate read-only pool (`mode=ro`, N
> connections). SQLite still serializes writes, but a read no longer waits for
> a job's short write transaction. Migrations run on the writer at boot before
> the read pool is used. The writer/read split is the strategy ADR-0003
> deferred; sqlite-vec, when adopted, needs a dedicated connection or a
> per-connection loader.

### 23.2 Stored State

SQLite stores:
- Projects, Goals, Tasks, Jobs, Actions, Artifacts.
- Prompt templates, Context bundles, Dormant Index entries.
- Evaluation records, Correction records.
- Preferences (project and global).
- HITL requests, Event logs.
- Token usage, Network rules.
- Model persona assignments, Configuration metadata.
- Strategy profiles, outcomes, and insights.
- Job notebooks (bounded working memory, ADR-0109).
- Daydream logs.

### 23.3 State Persistence Rules

State is serialized to SQLite:
- After every state-machine node transition.
- Before and after job phase transitions.
- After artifact creation.
- After evaluation.
- After user approval or rejection.
- Before sleep.
- Before shutdown.
- Before migration.

### 23.4 Backups

```yaml
backup:
  auto: true
  schedule: "0 3 * * *"
  max_local_backups: 10
```

Backups include the SQLite database. Configuration, prompt templates, feedback
records, and workspace metadata are not copied yet.

> **Implementation status (M7-T4).** Backups are live
> ([ADR-0054](docs/adr/0054-backups.md)): `internal/backup` schedules a
> VACUUM-INTO snapshot from `backup.schedule` (dependency-free 5-field cron),
> prunes to `max_local_backups`, and audits a `backup_created` event.
> `athanor backup` forces one; `athanor restore -from <file> -force` restores
> offline (daemon stopped). Only the SQLite database is snapshotted today;
> configuration/workspace metadata is not copied.

> **Retention (ADR-0127).** Events older than `retention.events_days` (default
> 365) are archived to gzip JSONL under `<state>/archive/events` and then
> deleted under a guarded exception to the append-only trigger. Daydream logs,
> closed budget windows, and resolved alarms use their own windows. Accepted
> artifacts, corrections, and quarantine rows are kept. Archive files are kept
> forever by default; `archive_keep_days` or `archive_max_bytes` can bound them.
> A SQLite backup does not include the archive directory, so a restore must
> copy `<state>/archive` alongside the database.

### 23.5 Migrations

- Versioned.
- Forward-only (no destructive down migrations).
- Embedded in binary.
- Backup before migration.
- Rollback only by restoring backup.

### 23.6 Recovery From Power Loss

- SQLite state is recovered from WAL.
- Incomplete job is flagged `interrupted` (a recovery flag on the Job record, §8.3 — not a state-machine state; the job retains its last committed state).
- Partial artifacts are marked `quarantined` or `draft`.
- Job resumes from last committed checkpoint on next startup.
- If no checkpoint is valid, job restarts with a recorded reason in `EventLog`.

> **Implementation status (F5).** Graceful shutdown extends this posture
> ([ADR-0060](docs/adr/0060-shutdown-semantics.md)): `SIGINT`/`SIGTERM` stops
> active Job Pods immediately and **abandons** in-flight phases rather than
> draining them, because §23.3 guarantees the last committed phase is durable
> and the boot `Recover` resumes exactly there. No new job state is
> introduced.

---

## 24. Power and Idle Policy

```yaml
power:
  require_ac_for_deep_work: true
  battery_pause_threshold_percent: 20
  idle_resume_after: 5m
  allow_battery_override: false
  pause_on_sleep: true
  resume_on_wake: true
  daydream_on_idle: true
```

| Condition | Action |
|---|---|
| AC power present and system idle | Resume or continue deep work / Daydreaming |
| Laptop on battery | Pause deep work |
| Battery below threshold | Save state and pause |
| User active | Reduce resource usage (throttle inference) |
| User idle for configured period | Resume full background execution |
| System sleep | Flush state and pause containers gracefully |
| System wake | Resume from checkpoint |

> **Capacity-aware concurrency (ADR-0072, amended by ADR-0096).** The default
> remains one job, one model call, and one Job Pod at a time, so the intended
> operating mode (one large model resident at the largest context) is the
> first-use guarantee. `limits.max_concurrent_jobs` is an operator ceiling: the
> autonomous profile may use it, while the interactive profile throttles back to
> one job. `limits.max_concurrent_llm_calls` remains independently serialized
> and should stay at 1 on a single-GPU/small-RAM host. The `autonomous` profile
> raises daydreaming and CPU quota, not job count.

---

> **Implementation status (M7-T1).** The §24 table is enforced by a pure
> `power.Decide` policy and a `Supervisor` poll loop
> ([ADR-0051](docs/adr/0051-power-supervisor.md)). The Darwin adapter reads
> `pmset`/`ioreg` and holds `caffeinate`; the Linux adapter reads
> `/sys/class/power_supply` and holds `systemd-inhibit`. The engine consults
> the resulting pause gate at each phase boundary and `ResumePaused` re-drives
> power-paused jobs on AC restore or wake. Sleep/wake is detected from a poll
> gap (a future IOKit/logind adapter is the event-driven upgrade); a
> power-paused job that survives a restart resumes on the next unpause.
>
> **Memory budgets (ADR-0102).** Host inference and runtime sandbox memory are
> separate budgets. The host budget counts the largest **configured persona**
> resident size (measured audit when available) against host RAM minus the
> OS/apps reserve and, on macOS, the Podman VM allocation. Installed-but-unused
> models do not count. The Job Pod ceiling is inside the runtime and is not
> added to the host model budget; the UI reports both and flags combined host
> pressure.
>
> **Household modes (ADR-0103).** `internal/operator` owns the persisted
> Deep/Full/Lite/Stopped mode and sits beside the power gate. Deep is
> unattended committed work; Full adds daydreaming when nothing better is
> queued; Lite is user-started work only, one job at a time with the Job Pod
> CPU ceiling halved; Stopped refuses new work, pauses active jobs
> (`paused_from` preserved), stops pods, and unloads configured models, with
> resume explicit. A temporary 30m/1h "use the computer" hold returns to Auto.
> Auto reads only an optional host heartbeat (`ATHANOR_PRESENCE_FILE`) and
> defaults to Full when it has no presence evidence, so it never claims the
> user is away.

## 25. Tool Interface

Tools are constrained, audited, and available only to Job Pods and the Core orchestrator.

| Tool | Description | HITL Required | Status |
|---|---|---|---|
| `read_file(path)` | Read one repository-relative file (ADR-0113); read-only observation, bounded | No | **Live** (code repair only) |
| `write_file(path, content)` | Write approved workspace file | No | Deferred |
| `list_files(path)` | List approved directory | No | Deferred |
| `search_files(pattern)` | Search workspace content | No | Deferred |
| `execute_code(language, code)` | Execute inside Job Pod | No | **Live** |
| `run_tests(command)` | Run project tests in Job Pod | No | **Live** |
| `lint(command)` | Run the project linter in Job Pod | No | **Live** |
| `git_operation(repo, op)` | Local Git operations (branch, commit) | No | Allowlisted; no route (Core commits directly) |
| `git_push(repo, remote)` | Push to remote | Yes | **Live** (HITL-gated Core action) |
| `fetch_url(url)` | Fetch through Gateway (Reader Mode) | No (if domain allowlisted) | **Live** |
| `search_web(query)` | Search through Gateway | No (if search engine allowlisted) | **Live** (inert until configured) |
| `browser_mode(url)` | Full browser in isolated Job Pod | Yes | Deferred |
| `query_memory(query)` | Hybrid vector + FTS retrieval from SQLite | No | **Live** |
| `context_swap(target_chunk_id)` | Swap dormant full-fidelity chunk into active context (**engine-executed**, ADR-0080) | No | **Live** |
| `create_artifact(type, content)` | Create versioned artifact | No | Deferred |
| `request_approval(type, details)` | Create HITL request | N/A | Deferred |
| `add_correction(category, reason)` | Create `CorrectionRecord` | No | Deferred |
| `install_package(name)` | Install system or language package | Yes | Deferred |

> The **Status** column is the honest picture: the nine-tool closed set
> (`execute_code`, `run_tests`, `lint`, `git_operation`, `fetch_url`,
> `search_web`, `context_swap`, `query_memory`, `read_file`) is live behind
> the per-job envelope, `git_push` is a HITL-gated **Core** action, and the
> remaining rows are deferred (see ROADMAP §7). `read_file` is a bounded,
> read-only observation the engine executes at the model's request during a
> code repair ([ADR-0113](docs/adr/0113-read-only-observation-tool.md)); the
> model still cannot call a tool directly or run a general tool loop.
>
> **Language scope (ADR-0101).** `execute_code` single-file execution is
> Python-only. A code candidate in another detected language (Go, Rust,
> JavaScript, TypeScript, Java, Ruby, PHP, shell) is staged as a file tree and
> exercised by the repository's real test command; generation is prompted in
> that language. Unknown languages get a language-neutral prompt.

> **Implementation status (F3-T5; ADR-0080).** Built: `execute_code`,
> `run_tests`, `lint`, `fetch_url`, `search_web`, `context_swap`,
> `query_memory` — the closed §25 set, each Core-executed behind the per-job
> envelope. **The model cannot invoke any of them:** the engine decides when to
> run an operation on a candidate; the prompt states this explicitly. A `code`
> project's tasks carry `execute_code`, `run_tests`, and `lint` as a per-task
> default (M9-T4) so the real test command can run; other capabilities stay
> tool-free unless the operator opts in. The agent reads repositories today
> through the M5-T8 indexing pipeline and `query_memory`. **Git-as-undo is live
> Core-side** (F3-T5,
> [ADR-0030](docs/adr/0030-git-as-undo.md)): accepting an artifact commits it
> to `.athanor/artifacts/<kind>/<id>` on an `athanor/<project>` branch and
> records the SHA on the artifact; push is HITL-gated and built (M6-T5,
> [ADR-0036](docs/adr/0036-hitl-git-push.md)): `athanor push` files a request
> and only an approved request runs `git push`. `git_operation` is
> in the closed set but has no route or handler — the Core commits directly
> rather than exposing git to a pod (M6 may revisit). `read_file` is live as a
> bounded, engine-executed code-repair observation (ADR-0113). Planned:
> `write_file`, `list_files`, `search_files`, `create_artifact`,
> `request_approval`, `add_correction`, `install_package`, `browser_mode`.

---

## 26. Skills and Extensibility

> **Superseded by [ADR-0079](docs/adr/0079-no-skills-runtime.md).** External
> skills and plugins are **unnecessary by design** and likely counterproductive:
> every need they serve has an internal, measured mechanism (configuration,
> personas, prompt/context policy, CorrectionRecords, project context/MCE, the
> selection/escalation layer, and the closed tool set). A missing capability
> becomes a built-in tool, not a user extension. The §25 tool envelope and the
> internal API are an **internal contract**, not an external plugin protocol.
> Untrusted input is scanned and never executed; there is no supported extension
> path. The historic skill object and rules below are retained for context only.
>
> **Capability recipes (ADR-0157).** The supported extension path is a recipe:
> a pinned OCI image plus a typed manifest (base digest, official sources with
> hashes/signatures, a closed install method, pinned packages, commands,
> checks, resources). A recipe carries no Athanor code and cannot grant tools,
> network, or credentials. It becomes usable only through the three-key gate:
> the engine validates the manifest/source policy/pins/SBOM/tests, a local
> model gives a cited advisory review, and the user records separate build and
> use consents. The base pod (Python plus the basics) is the only pre-approved
> capability set.

Custom jobs and extensions are Python-first.

### 26.1 Skill Object

```yaml
id: uuid
name: string
version: string
description: string
runtime: python
entrypoint: module:function
dependencies:
  - python_packages
permissions:
  - network
  - filesystem
  - subprocess
prompt_template: optional
oci_artifact: optional
```

### 26.2 Skill Rules

- Skills are versioned.
- Skills are packageable as OCI artifacts or local directories.
- Skills declare permissions explicitly.
- Skills are mounted read-only into Job Pods.
- Skills do not access credentials directly.
- Skills must pass Scanner inspection before mounting.
- Skill prompts are versioned with the skill.

Skills return structured results:

```json
{
  "status": "success",
  "artifacts": [],
  "logs": [],
  "metrics": {},
  "errors": []
}
```

---

## 27. User Experience

### 27.1 Primary Views

**Chat:** An engine-routed conversation surface ([ADR-0156](docs/adr/0156-engine-routed-chat.md)). Global read and project scopes; a deterministic router selects a closed intent, the engine gathers numbered sources, and the model writes prose with `[S#]` citations. The model never receives a tool schema or chooses an operation. The first slice is read-only (`/status`, `/jobs`, `/job`, `/artifact`, project `/read` and `/search`); mutating intents and web access arrive only behind confirmation/HITL gates.

**Dashboard:** Active jobs (with phase indicator), pending HITL approvals, failed jobs, recently completed artifacts, resource usage (RAM/VRAM/CPU), token usage (by persona/project), power state, active alarms, Daydreaming status.

**Watch View:** Live token stream, collapsible phase tree, tool call log, test output, evaluation scores, candidate artifacts with diff view, interruption queue, pause/stop/retry controls.

**Approvals:** Queue of pending HITL requests showing project, task, job, risk level, reason, requested action — with approve/reject/modify controls.

**Projects:** CRUD for settings, goals, documents, acceptance criteria, preferences. Task DAG visualizer. Versioned artifact history with status badges. Editable/mute-able correction records.

**Artifacts:** Versioned output browser. Revision diffs. Accept/reject (triggers structured feedback form). Open in workspace. View Git commit and `EvaluationRecord`. Export.

**Memory Browser:** Long-term memory entries, synopses, pinned context, Dormant Index viewer, compaction layers, correction records, retrieval test tool (query memory, see what comes back).

**Network Log:** Allowed/denied/rate-limited requests, domain approvals, Reader Mode extraction status.

**Security View:** Quarantined files, scan failures, prompt-injection detections, alarm history, kill switch, sandbox status.

**Statistics:** Approval rate, rejection rate and categories, token usage by persona/project, job success rate, test pass rate, average job duration, budget usage, Daydreaming productivity (artifacts proposed, corrections derived, memory compacted), strategy win rates by persona/phase/capability, active strategy insights with inline evidence.

**Settings:** Models and personas, context minimums, power policy, network allowlist, backup schedule, cloud fallback, token budgets, telemetry preferences, workspace paths, security level, Daydreaming config.

### 27.2 Morning Digest

An asynchronous dashboard summarizing overnight activity:
- Completed DAGs and tasks.
- Generated artifacts (draft and accepted).
- Failed jobs (with reasons).
- Pending HITL requests.
- Daydreaming output (documentation drafts, proposed corrections, memory consolidated).
- Token usage summary.

> **Implementation status (M7-T6).** The digest is live
> ([ADR-0055](docs/adr/0055-morning-digest.md)): `internal/digest.Build`
> aggregates a window over jobs (with failure reasons), goals/tasks,
> artifacts, pending HITL, active alarms, daydream logs, and token usage;
> `GET /digest?hours=N` and `athanor digest` expose it. Scheduled morning
> delivery can reuse the same aggregation.

> **Implementation status (M6-T8).** The local web UI is live
> ([ADR-0039](docs/adr/0039-local-web-ui.md)) at `http://127.0.0.1:7420/ui`:
> Dashboard (jobs + approvals + freeze, live phase via SSE), Projects
> (artifact history + diffs), Corrections (§18.4 form, mute/edit/promote), and
> Watch (streamed tokens + events, interruption notes, pause/resume/cancel/
> retry). The **Statistics** and **Memory Browser** views and the DAG
> visualizer remain backlog; the UI is loopback-only (§21.8).

---

## 28. Observability

### 28.1 Event Log Categories

Athanor logs structured JSON events to SQLite and `state/logs/`:

| Category | Events |
|---|---|
| `jobs` | State transitions, phase changes, retries, completions, failures |
| `recovery` | Checkpoint saves, crash recovery, interrupted job handling |
| `alarms` | Loop detection, resource limits, security flags, hallucination |
| `airlock` | Ingress/egress scans, quarantines, prompt-injection detections |
| `network` | Allowed/denied requests, rate limits, reader extractions |
| `podman` | Job Pod creation, teardown, socket access |
| `inference` | Model loads, context calculations, KV cache pressure, latency warnings |
| `feedback` | Correction creation, injection, applied counts |
| `strategy` | Profile/outcome capture, insight generation, promotion/expiry/muting, application decisions |
| `context` | Division events, compaction events, swap events, Dormant Index updates |
| `daydream` | Idle start/stop, actions taken, artifacts produced |
| `power` | AC/battery transitions, sleep/wake, throttle events |
| `backup` | Backup creation, migration execution |
| `retention` | Event archival, archive pruning, auxiliary pruning, retention failure |

### 28.2 Token Accounting

Local token accounting includes:
- Prompt tokens (per job, per persona, per project).
- Completion tokens.
- Total tokens.
- Estimated cloud cost (only if cloud enabled).
- Budget cutoffs and usage percentages.
- Usage by project.
- Usage by persona.
- Daydreaming usage (tracked separately for cost-benefit analysis).

> **Implementation status (ADR-0149).** `internal/telemetry` projects the
> immutable job/event/outcome/evaluation/artifact rows into one cost and
> quality report: prompt/completion/reasoning tokens, wall time, spend by phase
> and model, accepted-new vs accepted-previous, and grounded scores. It is
> read-only and model-free. The report is exposed at `GET /metrics?hours=N`,
> `athanor metrics`, and the Statistics view; `telemetry.enabled` hides the
> surface without stopping the audit. Energy (joules) is a later additive field.

---

## 29. Configuration Reference

The executable, always-current reference is [`config.example.yaml`](config.example.yaml)
(a test pins it to the built-in defaults). The excerpt below shows the core
shape; `execution.policy`, `job_pod`, `airlock`, `budget`, and `hitl` are
documented in that file.

```yaml
version: 2

agent:
  active_hours: "00:00-24:00"
  idle_threshold: 5m

power:
  require_ac_for_deep_work: true
  battery_pause_threshold_percent: 20
  idle_resume_after: 5m
  allow_battery_override: false
  pause_on_sleep: true
  resume_on_wake: true
  daydream_on_idle: true
  daydream_max_wall_time_minutes: 30

inference:
  default_backend: ollama
  ollama_url: "http://127.0.0.1:11434"
  cloud_enabled: false
  cloud_requires_approval: true
  # M3-T7.1 (ADR-0012): grammar-constrain the structured judgment
  # phases via Ollama JSON mode; default on.
  json_format: true
  # M3-T7.5b (ADR-0042): opt in to JSON-schema-constrained judgment
  # (stronger typing, but can run away on weak models); default off.
  json_schema: false
  # M3-T7.6b: cap output tokens per call (Ollama num_predict), a runaway
  # guard; 0 is replaced by this default.
  max_output_tokens: 4096
  # M3-T7.6b: disable thinking on thinking-capable models by default
  # (bounded, cheap, deterministic); true allows reasoning.
  think: false
  # M3-T7.1: sampler-seed policy on Temperature-0 judgment calls:
  # "off" (default, random) or "derived" (deterministic + audited).
  judgment_seed: "off"

personas:
  wide:
    model: "qwen2.5:7b"
    context_target: 65536
    temperature: 0.7
  tall:
    model: "qwen2.5-coder:32b"
    context_target: 16384
    temperature: 0.2
  main:
    model: "mistral-nemo:12b"
    context_target: 32768
    temperature: 0.4
  security:
    model: "phi3:3.8b"
    context_target: 8192
    temperature: 0.0
  alternative:
    model: "llama3.1:8b"
    context_target: 32768
    temperature: 0.8

context_engine:
  # Floors are role-scoped working-set requirements, not per-task constants (§12.6).
  coding_floor: 32768
  document_floor: 16384
  simple_floor: 8192
  compaction_temperature: 0.0
  enable_lossless_swapping: true
  kv_cache_warning_threshold: 0.85
  kv_cache_critical_threshold: 0.95
  # M5-T2 division bounds (§10.1): a source larger than max_source_bytes is
  # skipped with a `context` audit row; an oversized chunk is byte-split.
  division_max_source_bytes: 1048576
  division_max_chunk_bytes: 131072
  division_fallback_lines: 120
  # F5 automatic working set (ADR-0059): the Dormant Index publishes up to
  # repository_index_limit ranked project repository chunks per prompt (tier
  # 6); seed_active_chunk (default false) activates the top-ranked project
  # chunk into tier 3, bounded by seed_active_max_bytes.
  repository_index_limit: 20
  seed_active_chunk: false
  seed_active_max_bytes: 16384

execution:
  divergence_candidates: 3
  # M9-T4 (§13.1): a task the planner flags hard raises candidates to this
  # ceiling ("for hard tasks: up to 10").
  max_hard_task_variations: 10
  judge_persona: security
  # F5 code acceptance gates (ADR-0058): a code-capability candidate cannot
  # pass unless its test command ran and passed (require_tests_for_code) or
  # it carries a documentation construct (require_documentation_for_code).
  # Both default true; set either false to restore the pre-F5 behavior.
  require_tests_for_code: true
  require_documentation_for_code: true
  min_judge_confidence: 0.7   # comparison confidence threshold in §19.3
  # Wall-time budgets are enforced per Dialectical phase (planning, diverging,
  # evaluating, reflecting, synthesizing, comparing). A single global job timeout
  # cannot fairly cover both a quick reflection and a full test-suite run in a
  # Job Pod; per-phase defaults are derived from these budgets.
  phase_wall_time_budgets:
    planning: 120s
    evaluating: 600s        # must accommodate Job Pod boot + test suite
    default: 300s
  # M6-T1 (ADR-0032): bounds the decomposer validator enforces on a task
  # graph before it is persisted.
  dag_max_tasks: 25
  dag_max_depth: 6
  dag_max_total_jobs: 100
  # M6-T2 (ADR-0033): when true, goal submission decomposes the goal and
  # schedules its ready tasks instead of creating a single task.
  dag_decomposition: false
  # ADR-0101: fixtures must live under this root when they are outside the
  # project repository. Empty means "use repository_path"; a fixture with
  # neither boundary is refused.
  # fixture_root: "/path/to/fixtures"
  # M6-T3 (ADR-0034): retries a failed task gets before it blocks and
  # escalates; 0 disables retries.
  max_task_retries: 2

strategy_analysis:
  enabled: true
  min_cohort_size: 20
  min_accept_rate_delta: 0.15
  auto_promote: false            # promote conservative insights without HITL
  max_active_insights: 10
  strategy_notes_in_prompts: true
  # M8-T28 (ADR-0067): a winning technique (an execution operation) whose
  # grounded evidence clears technique_min_accept_delta auto-activates, bounded
  # by max_active_insights and reversible via mute. Persona/candidate insights
  # keep the HITL gate; guidance is advisory and never narrows the repertoire.
  auto_activate_techniques: true
  technique_min_accept_delta: 0.20

limits:
  # A ceiling, not a target (ADR-0144). 0 uses the measured capacity plan;
  # 1..100 is an explicit operator ceiling. Lite/Stopped throttle; Full/Deep
  # use capacity. Multiple resident models also require the Ollama server's
  # OLLAMA_MAX_LOADED_MODELS / OLLAMA_NUM_PARALLEL to allow them.
  max_concurrent_jobs: 0
  max_concurrent_llm_calls: 0
  max_concurrent_fetches: 5
  max_tasks_per_hour: 20

network:
  default_policy: deny
  allow_list: []
  rate_limit_per_minute: 30
  max_response_bytes: 10485760
  reader_mode_default: true

backup:
  auto: true
  schedule: "0 3 * * *"
  max_local_backups: 10

logging:
  level: info
  categories:
    - jobs
    - recovery
    - alarms
    - airlock
    - network
    - podman
    - inference
    - feedback
    - strategy
    - context
    - daydream
    - power
    - backup

hitl:
  # M6-T4 (ADR-0035): the §20 human-in-the-loop queue. default_ttl bounds
  # how long a pending request waits before it expires and denies by
  # default; expiry_interval is how often the daemon sweeps overdue
  # requests.
  default_ttl: "24h"
  expiry_interval: "1m"
```

> **Implementation status (2026-11-06).** `limits.max_tasks_per_hour` is
> enforced at the budget admission gate (`internal/engine/horizon.go`): a job
> that would exceed the hourly cap waits rather than starting. The following
> The remaining declared-but-unwired surface is `airlock.scanners.*` (the
> resolved scanner registry is authoritative) and the reserved cloud backend
> (`inference.default_backend: cloud` is accepted with a warning, but no cloud
> client exists). Removed dead knobs are not accepted as configuration. See
> `config.example.yaml` for the same note.

---

## 30. Installation and Onboarding

### 30.1 Prerequisites

**Required:**
- Podman (rootless mode capable).
- Ollama or another inference endpoint.
- Sufficient disk space.
- Git.

**Optional:**
- Python (for skills development).
- ClamAV (for file scanning).
- Language-specific toolchains (for Job Pods).
- Media tools (for media capabilities).

> **macOS:** Podman runs inside a VM (`podman machine`). Athanor's memory budgeting and sleep/wake coordination account for the VM automatically; expect somewhat higher baseline overhead than on Linux.

### 30.2 First-Run Doctor

```bash
athanor doctor
```

**Checks:**
- Podman installed and rootless mode available.
- Podman socket reachable.
- Ollama reachable.
- Available RAM and VRAM.
- Disk space.
- Filesystem locking support.
- Git installed.
- Workspace permissions.
- Power policy.
- Network configuration.
- Model availability (per persona) — with remediation: if a persona model is missing, Doctor offers to run the equivalent `ollama pull` command.
- Context feasibility (can hardware meet context floors?).

Doctor proposes fixes where possible.

> **Implementation status (M7-T5).** `athanor doctor` is live
> ([ADR-0050](docs/adr/0050-doctor.md)): `internal/doctor` runs the checks
> over an injected OS boundary and `cmd/athanor/doctor.go` supplies the real
> probes (Podman rootless check, Ollama reachability + per-persona model
> presence with `ollama pull` remediation, memory, disk, state-dir
> writability, Job Pod image, §12.6 context feasibility, network policy).
> The power-policy check reports the configured posture; the live AC/battery
> read arrives with the M7-T1 watcher.

### 30.3 First Project

The first-run flow does not open a generic chat. It creates a project.

```yaml
name: unique
goal: "One sentence describing the objective."
capabilities: inferred (read-only)
initial_documents: optional
acceptance_criteria: optional
start_immediately: boolean
```

After creation, the user can:
- Start immediately and watch execution.
- Queue for later.
- Create additional projects.

### 30.4 Cloud Warning

If the user configures a cloud endpoint:

```text
Cloud inference is optional.
Athanor is optimized for local iterative execution.
Cloud calls may increase cost quickly, especially during multi-pass evaluation.
Enable cloud usage only as a fallback or for explicitly approved tasks.
```

Requires explicit confirmation.

---

## 31. Testing Strategy

### 31.1 Unit Tests
- State machine transitions.
- DAG decomposition and cycle detection.
- MCE KV-cache math and dynamic trigger logic.
- Temp 0.0 compaction determinism (same input → same output).
- Prompt assembly order and token accounting.
- Feedback injection ordering by severity and scope.
- Configuration parsing and validation.
- Strategy aggregation determinism and insight lifecycle transitions.

### 31.2 Integration Tests
- Podman Job Pod creation and strict teardown validation.
- Workspace mounting and Git atomic commit verification.
- Gateway allowlist enforcement and Reader Mode markdown extraction.
- Scanner quarantine behavior for symlinks, executables, and path traversal.
- SQLite WAL persistence and recovery after simulated crash.
- `context_swap` tool: verify chunk loaded matches original byte-for-byte.

### 31.3 Security Tests
- Symlink escape attempts.
- Path traversal payloads.
- Prompt-injection payloads in uploaded documents.
- Podman socket misuse attempts from Job Pods.
- Credential leakage detection (verify secrets never appear in Job Pod environment).
- Kill switch activation and frozen mode enforcement.

### 31.4 End-to-End (E2E) Tests
- **Code Project:** Submit a goal to implement a Python REST endpoint. Verify: DAG decomposition → test generation → implementation candidates → test execution → evaluation → Git commit → artifact accepted. All without user intervention.
- **Daydreaming:** Trigger idle state. Verify: memory compaction runs → repository indexed → documentation draft generated → DaydreamLog persisted.
- **Recovery:** Kill Core Pod mid-job. Restart. Verify: job resumes from last checkpoint → partial artifacts quarantined → no state loss.
- **Context Swap:** Submit a task requiring a large repository. Verify: Dormant Index generated → LLM issues `context_swap` → correct chunk loaded byte-for-byte → LLM continues execution.
- **Feedback Loop:** Reject an artifact with a structured reason. Verify: `CorrectionRecord` created → injected into next job → LLM avoids the identified mistake.
- **Strategy Analysis:** Run enough synthetic jobs with known outcomes to cross `min_cohort_size`. Verify: profile + outcome captured for every job → insight proposed at threshold → proposed insight does not affect prompts → approved insight biases the next persona plan (logged in EventLog).

---

## 32. Deployment

Athanor is deployed via a single CLI binary (`athanor`) which:

1. Bootstraps the Host Adapter (OS-level bridge).
2. Provisions the rootless Podman environment.
3. Pulls OCI images for the Core Pod and Job Pod base images.
4. Runs `athanor doctor` to validate hardware and prerequisites.
5. Starts the Core Pod.
6. Opens the local UI (or provides CLI interface for headless deployments).

**Headless deployment:**
- Host Adapter is optional.
- Core Pod runs directly via systemd or launchd.
- UI is accessed via localhost port forwarding (SSH).

**Update process:**
- Pull new OCI image.
- Run migrations (forward-only, embedded in binary).
- Restart Core Pod.
- Resume from checkpoint.

> **Implementation status (M7-T7/T8; M9-T5; [ADR-0078](docs/adr/0078-core-pod-only-runtime.md)).**
> `make jobpod-image` builds the Job Pod base image and `make core-image` builds
> the **Core Pod** OCI image ([ADR-0069](docs/adr/0069-core-pod-packaging.md));
> `scripts/install.sh [--service]` installs the client and a systemd user unit
> (Linux) or launchd agent (macOS). **The Core Pod is the only supported
> runtime:** the installer/`start` run the container, and the soak measures it.
> The host binary is a client and a development/testing tool; its `serve`/`go
> run` mode is an unsupported escape hatch. The fresh-install demo and the §31.3
> audit sign-off are Gate G7 human checkpoints.
