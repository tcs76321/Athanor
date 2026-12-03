<div align="center">

# ⚗️ Athanor

### The alchemical LLM furnace.

### A local-first workshop for goals that need more than one answer.

**Local-first · Container-native · Semi-autonomous · Built to burn 24/7**

**License: [AGPL-3.0](LICENSE)**

</div>

---

An *athanor* is an alchemical furnace designed to burn continuously without interruption. Athanor is a local-first, container-native, semi-autonomous agent system that runs on your own hardware, works while you sleep, and never sends your data anywhere unless you explicitly allow it.

You give it a **goal**. It autonomously decomposes the goal into a Directed Acyclic Graph (DAG) of tasks, then executes those tasks through a **Dialectical Execution Engine** that generates multiple candidates, tests them in isolated containers, evaluates them deterministically, and keeps only the best result. A **Multidimensional Context Engine (MCE)** maintains full-fidelity memory across long sessions through lossless division and deterministic Temp 0.0 compaction. When idle, it *daydreams* — consolidating memory, indexing repositories, and proactively documenting code.

## Core Characteristics

| | |
|---|---|
| 🏠 **Local-First** | Ollama by default. Cloud inference is reserved but not implemented in 0.0.0; local inference is the only supported backend. |
| 🔁 **24/7 Endurance** | Survives sleep, power loss, Podman restarts, and Ollama restarts. Resumes from checkpoint. |
| 📦 **Container-Native** | Rootless Podman. A persistent Core Pod (control plane) plus ephemeral, hardened Job Pods for execution. |
| 🧠 **Multidimensional Context** | Lossless AST/structural division for code and data; deterministic Temp 0.0 compaction for logs and conversations. |
| 📈 **Self-Improving** | Structured `CorrectionRecord`s are captured from test/evaluator/security/comparison/loop/budget rejections and from user feedback, then injected into future prompts via vector similarity — plus automatic win/loss mining of execution strategies. |
| 💭 **Daydreaming** | Idle cycles consolidate memory, index repositories, and proactively document code — always as reviewable drafts. |
| 🔒 **Secure by Default** | Internet Gated Reader (no browser, no JavaScript), file airlock with ClamAV/YARA scanning, ephemeral hardened Job Pods. |
| ✅ **Goal-Oriented Validation** | Goals become tasks with explicit `AcceptanceCriteria`. Artifacts are validated before synthesis and compared against prior best before acceptance. |

## Key Concepts

| Concept | One-liner |
|---|---|
| **Dialectical Execution Engine** | Multi-phase, multi-temperature state machine: diverge → evaluate → reflect → synthesize → compare. Multiple candidates enter; the deterministically-judged best leaves. |
| **Multidimensional Context Engine (MCE)** | N-dimensional memory system. Code is divided losslessly by AST/structure; logs and conversations are compacted deterministically at Temp 0.0. |
| **Model pool and presets** | The measured pool is the primary repertoire; Athanor ranks and casts models per phase. The legacy five roles — `wide`, `tall`, `main`, `security`, `alternative` — are compatibility presets over the pool ([ADR-0104](docs/adr/0104-composition-space-not-personas.md)). |
| **Job Pods** | Ephemeral, rootless Podman containers with read-only rootfs, no network, and resource limits. One per execution, destroyed after. |
| **CorrectionRecords** | Structured negative feedback (category, severity, derived rule) captured from engine rejections and human feedback, so every failure can improve a future job. |
| **Strategy Insights** | Automatic win/loss analysis of execution strategies (personas, temperatures, candidate counts). Statistical evidence only; advisory until approved. |
| **Daydreaming** | Budget-limited idle-time jobs: memory consolidation, repo indexing, skill refinement, proactive documentation. Output is always draft status. |
| **HITL Queue** | Human-in-the-loop as a live approval queue, not a report. External, irreversible, or high-risk actions pause for you. |
| **File Airlock** | All files entering or leaving agent-managed space pass through symlink/traversal/malware/prompt-injection scanning. |

## Architecture at a Glance

```text
Host Adapter (power, sleep, idle)  →  Core Pod [core · gateway · scanner · ui]
                                          │
                    ┌─────────────────────┼─────────────────────┐
                    ▼                     ▼                     ▼
                 SQLite               Ollama               Job Pods
              (WAL + vectors)      (local inference)    (ephemeral,
                                                        sandboxed execution)
```

Full topology, isolation rules, and every subsystem are documented in [`ARCHITECTURE.md`](ARCHITECTURE.md).

## Quick Start

### Prerequisites

**Required:**
- [Podman](https://podman.io/) (rootless mode capable)
- [Ollama](https://ollama.com/) with at least one chat model pulled; the onboarding wizard can qualify and rank a pool. Legacy `personas:` presets remain supported in the config reference.
- Git

**Optional:**
- ClamAV (file scanning) and YARA (rule-based detection)
- Python (for skill development)
- Language toolchains for Job Pods; the default image is Python-only (see [docs/job-pod-images.md](docs/job-pod-images.md)); media tools for media capabilities

> **macOS note:** Podman runs inside a VM (`podman machine`) on macOS. Athanor's Host Adapter accounts for this overhead automatically.

### Install & First Run

> **Install (M7-T7/T8; ADR-0078):** the supported runtime is the **Core Pod**.
> From a clone, `sh scripts/install.sh` builds the Job Pod and Core images if
> missing, writes a Core Pod config, starts the container, waits for
> `/healthz`, prints `http://127.0.0.1:7420/ui/welcome`, and opens the first-run
> wizard (use `--no-open` on a headless host). Add `--service` for a systemd
> user unit / launchd agent that supervises the container. The host binary is
> the client and a development tool; `make run` / `athanor serve` is an
> unsupported dev escape hatch (`install.sh --host --service` keeps the old
> host service for development only).
>
> **Vocabulary.** The **Core Pod** is the long-lived container that runs the
> orchestration process (the "Core"); **Job Pods** are ephemeral and isolated.
> The host binary is a **client** and a development tool. There is no supported
> host daemon: if you see "daemon" in older code or docs, read it as "Core".

```bash
make build
sh scripts/install.sh                        # Core Pod, images built if absent
./bin/athanor project create -name demo -goal "Write a short essay about why local-first software matters."   # infers capabilities; starts the first job
./bin/athanor job watch -job <job-id>        # streams every phase; ends with the draft artifact
./bin/athanor goal submit -project <id> -goal "Summarize it in five bullet points."   # optional follow-up goal
```

For a code project in the supported Core Pod, put the repository under
`~/athanor/repos` on the host; that directory is mounted at the same path
inside the Core. The installer creates it.

### Fresh first-use instance

For repeated first-use walkthroughs, `make fresh` wipes the clean Core Pod
instance, backs up the old host config/scratch/state and Podman volumes to
`~/athanor-fresh-backups/<timestamp>`, recreates a minimal Core config, and
starts a clean `/ui/welcome`. Repositories under `~/athanor/repos` are never
touched. `make fresh FRESH_ARGS="--no-backup --no-start"` resets without
starting; `scripts/fresh-core.sh --help` lists the overrides.

For host-side development without a container, `make run` still works (it is
not the supported runtime). Full walkthrough (including the kill switch and
crash recovery): [docs/demo-m1.md](docs/demo-m1.md) — that script is the Gate G1
demo.

The eventual flow:

```bash
# 1. Validate your hardware and environment (proposes fixes where possible)
athanor doctor

# 2. Start the Core Pod (the supported runtime)
athanor start
```

Athanor does not open a generic chat. The first-run flow creates a **project**:

```yaml
name: my-rest-api
goal: "Build a small REST API for managing a personal book collection."
acceptance_criteria:
  - "pytest passes with >90% coverage on new endpoints"
start_immediately: true
```

Then watch it work in real time from the Watch View, or queue it and check the Morning Digest later.

> ⚠️ **Cloud warning:** Cloud inference is **not implemented in 0.0.0**. The
> configuration field is reserved; selecting it does not add a cloud client, and
> the Core still talks to Ollama. When cloud mediation lands it will be
> non-default, budget-gated, and HITL-approved, because multi-pass evaluation can
> increase cost quickly.

## What It Feels Like

| Workflow | You provide | Athanor delivers |
|---|---|---|
| **Code** | A goal + repository | DAG of tasks → test-driven implementation candidates run in Job Pods → evaluated, compared, committed on an agent-created branch |
| **Explore** | An exploratory goal | A guided brief → a portfolio of directions within the goal → the direction you choose → three reviewable plans (deterministic plan as fallback) → the plan you approve |
| **Research** | A question + allowlisted domains | Reader Mode extraction (no JS), cited summaries, contradiction analysis, report artifact |

## Status

### What works today (M0–M7 code-complete; M8 validation in progress; M9 — 0.0.0 — in progress)

- **First-class GUI foundation + onboarding (0.0.x).** The local UI is now a
  project-centric workshop: a side rail with Home, Inbox, Projects, Library,
  Insights, and System; a Monokai base theme (with Ember Paper and other
  themes in Settings); safe Markdown reading for artifacts and plans; global
  search; and a first-run wizard (`/ui/welcome`) that runs the doctor checks in
  the browser, detects RAM/CPU/disk and proposes Job Pod resource limits,
  lists installed models, self-selects a model for each persona (with an
  apply-to-config option and a restart notice), pulls missing models only with
  explicit consent, runs the optional qualification, and hands the operator to
  their first project. The supported runtime remains the Core Pod.
- **Engine-routed chat (ADR-0156).** `/ui/chat` and each project's Chat tab
  provide a conversational surface without giving the model tools. A
  deterministic router chooses a closed read intent, the engine gathers
  numbered sources (project records, job events, artifacts, repository files,
  bounded search, and static web pages through the gateway), and the model
  writes prose with `[S#]` citations. The model never selects an operation;
  the global scope is read-only, the Workshop scope can create a project from
  an explicit `/new <goal>`, and project chat can start a run with `/run
  <goal>`; mutating/JS-rendered actions beyond those explicit commands remain
  behind confirmation and HITL gates.
- **Capability recipes, not plugins (ADR-0156/0157).** The base pod is Python
  plus the basics. Any other technology is a standard OCI image with a typed
  manifest: pinned base/source/package digests, a closed install method (no
  `curl | sh`), official-source policy, SBOM, and commands. The engine
  validates, a local model gives a cited advisory review, and the user records
  separate build and use consents in a durable ledger, and an approved recipe
  can be pinned to a project so its Job Pod uses the pinned image. There is no
  third-party plugin or MCP runtime; an integration is first-party code under
  the same gate.
- **One intent, two decisions (ADR-0132).** A project is created from one
  required field, the goal; name, repository, limits, and sources are optional
  context on the same record. Athanor infers a **direct** path (one plan) or an
  **explore** path (a compact direction portfolio, then one plan), and the
  operator approves before work starts. The separate brief form, its stored
  status, the project-level criteria field, and the duplicate goal are gone.
  The `internal/intake` service is the single state machine behind the UI and
  the HTTP API.
- **Project onboarding, discovery, and research limits.** Creating a project
  now continues into a guided brief: clarify the outcome, the limits, the
  success criteria, and the sources Athanor may read. Goals get a **portfolio**
  of directions (problem, scope, approach, deliverable, check, with optional
  risks and assumptions) instead of one generated document; the operator
  chooses a direction, generates **three reviewable plans** from one seed call
  plus one expansion per plan, and approves one that creates
  dependency-ordered tasks. The deterministic plan remains the zero-cost
  fallback. The classic interview is retired. Discovery and
  planning use the measured model pool, are bounded, and never invent facts or
  citations; only human-approved sources are fetched through the gateway. See
  [ADR-0094](docs/adr/0094-project-discovery-portfolio.md),
  [ADR-0095](docs/adr/0095-first-class-gui-and-onboarding.md), and
  [ADR-0097](docs/adr/0097-ai-plan-candidates.md).

- **Capacity-aware concurrency and large hosts.** The shipped default is still
  one job and one resident model, but `limits.max_concurrent_jobs` is now a real
  operator ceiling: the autonomous power profile may use it, while interactive
  use throttles back to one job; inference stays independently serialized. The
  doctor reports an NVIDIA GPU when the host probe can see one, and the
  [Linux/GPU guide](docs/linux-gpu.md) covers the 32 GiB / 1080 Ti class.
  Job Pod limits are an adaptive ceiling rather than manual knobs: code/media
  tasks get the full sandbox, document/text tasks get a smaller share, and the
  Resources step distinguishes runtime memory from host memory while leaving
  CPU, `/tmp`, and PIDs automatic.
  [ADR-0096](docs/adr/0096-capacity-aware-concurrency.md),
  [ADR-0098](docs/adr/0098-adaptive-job-pod-limits.md).

- **Measured model fit.** `athanor models -audit` loads each configured model
  at its context target and records the actual resident size (weights + KV) in
  `model-fit.json`; `athanor start` refuses a measured non-fit or a stale plan,
  and the Setup page shows the same audit. Embedding models are never persona
  candidates. [ADR-0099](docs/adr/0099-measured-model-fit.md).

- **0.0.0 capability + packaging (M9).** The self-refine repair loop
  (`execution.self_refine`, on by default) feeds the failing test's output back
  into a re-verified repair; the `data` capability has a deterministic JSON-Schema
  verifier (`execution.data_schema`); a task the planner flags hard — *or* one the
  model keeps failing — raises divergence candidates; and `make core-image` builds
  the **Core Pod** OCI image ([ADR-0069](docs/adr/0069-core-pod-packaging.md)).
  Model qualification + the routing recommendation are in
  [docs/qualification-smoke-m9.md](docs/qualification-smoke-m9.md); plan in
  [docs/0.0.0-plan.md](docs/0.0.0-plan.md). The **Core Pod is the only supported
  runtime** ([ADR-0078](docs/adr/0078-core-pod-only-runtime.md)); the host binary
  is a client/development tool. The first-use workflow — install, onboarding,
  first project, review, and the two-day cycle — is
  [docs/first-use.md](docs/first-use.md); the **frozen benchmark** is the
  per-major controlled study — the soak is one run shape — and it must report
  MCE-sensitive mechanism metrics (retrieval, context/KV, compaction), not just
  pass rates ([ADR-0075](docs/adr/0075-frozen-corpus-compass.md)).
- **Research and daily news (0.0.x).** A research block can discover sources
  through the configured search engine, fetch them through the allowlisted
  gateway, and cite them; a denied host files a one-click project grant request
  instead of failing silently. News cycles read a local `wire/` directory or
  an RSS/Atom/RDF feed, enforce the `New` / `Previously reported` split with a
  **coverage ledger**, and schedule in local time. The project **workbench**
  shows the latest report, sources, grants, coverage, and next run.
  [Demo](docs/demo-research-news.md); decisions in
  [ADR-0137](docs/adr/0137-untrusted-content-and-instruction-hierarchy.md),
  [ADR-0138](docs/adr/0138-contained-source-layer.md),
  [ADR-0139](docs/adr/0139-two-level-network-policy.md),
  [ADR-0140](docs/adr/0140-engine-driven-research-discovery.md),
  [ADR-0141](docs/adr/0141-coverage-ledger.md),
  [ADR-0142](docs/adr/0142-timezone-aware-schedules.md), and
  [ADR-0143](docs/adr/0143-operator-workbench.md).

- **Benchmark v5 — the 0.0.0 instrument (candidate).** v5 is the benchmark
  0.0.0 is gated on ([ADR-0136](docs/adr/0136-v5-grounded-agency-benchmark.md)):
  two local generators, a pinned roster, deterministic/external labels, and a
  committed reconciliation report
  ([evidence](docs/probes/runs/bench-v5-20261111-merged/README.md)). The utility
  claim is component-gated (briefs, tuning news, held-out day2, completion);
  the old "90% of five tasks" aggregate is no longer a claim. Quality is
  `not_measured` until two anchor-qualified judges agree. `make bench-v5-verify`
  recomputes the report from committed rows and fails on a stale number, a
  moved digest, or a ghost claim. v2 remains the historical pilot
  ([findings](docs/probes/bench-v2-p0-findings.md)).
- **Daemon on loopback** (`http://127.0.0.1:7420`). Config falls back to built-in defaults when `config.yaml` is absent; missing config is not an error on a fresh clone. `/healthz` reports status, version, uptime.
- **CLI client.** `project create`, `goal submit`, `job watch`, `artifacts`, `freeze`, `unfreeze`, `doctor`, `models`. Talks to the Core Pod over loopback, except `doctor` and `models`, which inspect the local host directly.
- **Doctor (M7-T5).** `athanor doctor` checks rootless Podman, Git, Ollama reachability, every persona model (with `ollama pull` remediation), memory, disk, state-dir writability, the Job Pod image, §12.6 context feasibility, and the network posture — failing loudly on hard prerequisites and warning on advisories. [ADR-0050](docs/adr/0050-doctor.md).
- **Power/idle policy (M7-T1).** A pure §24 policy + poll supervisor drives the profile from real AC/battery/idle (macOS `pmset`/`ioreg`, Linux `sysfs`/`xprintidle`), pauses deep work on battery/sleep, re-drives it on AC restore/wake, and holds `caffeinate`/`systemd-inhibit` while autonomous work runs. Daydreaming activates only on AC + idle. [ADR-0051](docs/adr/0051-power-supervisor.md).
- **Daydreaming engine (M7-T2).** All five in-scope §17.1 idle actions run
  (memory consolidation, repository exploration, proactive documentation,
  feedback review, strategy mining); each writes a §17.3 `DaydreamLog` row and
  is draft-only/never-commits. [ADR-0052](docs/adr/0052-daydream-engine.md).
- **Alarms (M7-T3).** The nine §22.3 categories and four levels are persisted
  and monitored; a `critical` alarm freezes the system. `GET /alarms` and
  `athanor alarms [-resolve <id>]` expose the queue. [ADR-0053](docs/adr/0053-alarms.md).
- **Backups (M7-T4; M9-P1d).** Scheduled VACUUM-INTO snapshots with retention
  (`backup.schedule` / `max_local_backups`), `athanor backup -container
  athanor-core` (or the host-dev `-state-dir` path), and an offline
  `athanor restore -container ... -from <file> -force` / host equivalent.
  [ADR-0054](docs/adr/0054-backups.md).
- **Morning Digest (M7-T6).** `GET /digest?hours=N` / `athanor digest` summarize
  a window's jobs (with reasons), artifacts, approvals, alarms, daydream
  output, and token usage. [ADR-0055](docs/adr/0055-morning-digest.md).
- **Projects have capabilities, not archetypes (ADR-0093).** A project is a goal, a repository, and criteria. The system infers its capability set (`code`, `data`, `document`, `text`, `media`) from the goal and repository; each task gets one primary capability and its own verification. The UI no longer asks for an archetype or a test command: the test command is detected from the repository (`go.mod`, `pyproject.toml`, `package.json`, `Cargo.toml`, `Makefile`, and so on). Mixed projects are supported.
- **Language-aware code generation (ADR-0101).** The planner may name the artifact language; repository manifests and the detected test command are the deterministic fallback. Python keeps the direct `python solution.py` shorthand, while Go/Rust/JS/Java/Ruby/PHP/shell candidates are staged as trees and exercised by the repository's real test command. Unknown languages get a language-neutral prompt rather than a Python assumption.
- **Acceptance is evidence-backed (ADR-0100).** A failed real test cannot be overturned by a cheaper candidate; a verifier-passed follow-up is accepted at or above the previous score even when only one model family is installed; candidate tests run in a fresh work tree per candidate; and engine rejections produce CorrectionRecords.
- **Walking-skeleton pipeline.** Submit a goal → queued → context_building → planning → diverging → evaluating → (reflecting) → synthesizing → comparing → completed. Draft artifacts persist under `state/artifacts/` with SHA-256 content hashes; the supersede chain is linear.
- **Dialectical engine (M3-T1 + M3-T2).** N-candidate divergence (default 3) feeds the evaluation phase, which runs the security persona at Temperature 0.0 with a per-capability §19.1 rubric (`internal/engine/acceptance/rubric.go`) and persists one `EvaluationRecord` per candidate. The §19.3 deterministic guard (`acceptance.Decide` in `internal/engine/acceptance/decide.go`) downgrades an LLM `winner: new` verdict when no record meets `better_than_previous + confidence > min_judge_confidence`. Per-phase wall-time budgets emit a `context_deadline_exceeded` audit row on timeout.
- **Append-only audit log.** Every state transition writes a `jobs` event in the same transaction as the state update. `GET /jobs/{id}/events` returns the full chain.
- **Kill switch.** `POST /freeze` freezes; `DELETE /freeze` unfreezes with a required reason. Frozen state persists in `system_state` and survives restarts.
- **Crash recovery.** `kill -9` mid-job leaves a usable database; restart resumes from the last committed phase.
- **Container spine.** `internal/jobpod` owns the Podman Job Pod lifecycle (Start/Stop/Get/Sweep), platform-split hardening flags (Linux seccomp, Darwin no-op), and an in-memory per-job token (the read-only `/run/athanor` mount is opt-in). Wired into Core boot for a startup sweep of orphan pods.
- **Internal API behind bearer tokens.** Job Pods authenticate to the Core at `/internal/v1/` (job context, heartbeat, log, `execute_code`, `run_tests`, `lint`, `fetch_url`, `search_web`, `context_swap`, `query_memory`) with a 16-byte random hex token bound to their job ID. Gate G2 (`internal/gate/gate_g2_test.go`) structurally proves every route is wrapped in `authMiddleware`, every tool handler consults the per-job envelope, and the gateway-tool, `context_swap`, `query_memory`, and `read_file` routes are registered. The closed tool set is `execute_code`, `run_tests`, `lint`, `git_operation`, `fetch_url`, `search_web`, `context_swap`, `query_memory`, `read_file` (M2-T4 → ADR-0113); `git_operation` is allowlisted but has no route or handler yet (M6).
- **Tool envelope.** For a `code` task, `phaseEvaluate` runs the LLM's proposal in a Job Pod (`execute_code` → `run_tests` → `lint` envelope), persists a `code` artifact with exit code, stdout, stderr, and duration, and folds the test/lint result into the verdict. **The model cannot invoke these tools** ([ADR-0080](docs/adr/0080-engine-executed-tools.md)); the engine decides when to run them. Disallowed tools are rejected with 403 and audited; the engine treats a `tool_disallowed` as a soft-fail, and the code acceptance gate rejects a candidate whose test command did not run. The dispatch is live end-to-end (M2-T4b, [ADR-0024](docs/adr/0024-engine-pod-dispatch.md)): the engine starts a per-job Job Pod, the internal API execs the tool call into it, and the pod is destroyed at terminal state.
- **Containment guarantee (Gate G1).** An AST-walking test in `internal/gate/gate_test.go` fails the build if any production source imports a tool-execution capability. The M1 agent is provably LLM + storage only. See [docs/demo-m1.md](docs/demo-m1.md).
- **Path containment library (M4-T1).** `internal/airlock/paths` is the §21.3 file-airlock path-containment layer every externally-influenced file operation routes through ([ADR-0029](docs/adr/0029-file-io-containment-scope.md) records the scope). Three defenses in depth: `Resolve` rejects absolute paths, traversal (`../`), and NULL bytes; `Validate` rejects device / FIFO nodes, setuid / setgid bits, symlink escapes, and unexpected executables; `OpenNoFollow` issues the open with `O_NOFOLLOW` so the kernel refuses a symlink at the final component (closing the final-component TOCTOU window; an intermediate-directory swap would need `openat2`/`RESOLVE_BENEATH`, which is not used). The `O_NOFOLLOW` constant is the only `syscall` identifier reachable in `internal/`, and it's reached only through build-tag-gated wrappers (`paths_linux.go`, `paths_darwin.go`) that Gate G1's rule 5 allowlists. Adversarial-corpus tests cover every rejection class; a `testing/quick` property test (200 random samples) asserts every unsafe (root, rel) input returns `ErrAbsolute` or `ErrTraversal`; an `O_NOFOLLOW` behavioral test verifies the kernel defense end-to-end (skips on GOOSes without `O_NOFOLLOW`).
- **Ingress pipeline (M4-T2).** `internal/airlock/ingress` watches `<state>/workspace/inbox/` with `fsnotify`, routes new files through `airlock/paths` + the per-pipeline scanner registry, and disposes to `.processed/` or `quarantine/`. The `quarantined_files` table (migration 0008) records every quarantine with the deciding scanner's reason; clean files are audited under `category=airlock, event=accepted`. Scanner-absent degrades to `VerdictUncertain` at scan time (fail-closed; the `cmd/athanor/scanners/` ClamAV / YARA adapters are external and may not be installed). The watcher is bound to the Core.s lifetime; deferred `Close` drains the pending queue before the process exits.
- **Pluggable scanners (M4-T3).** `internal/airlock/scanner` owns the `Scanner` interface (pure, streaming-aware, explicit verdict: `Clean` / `Uncertain` / `Rejected`) and the per-pipeline registry. In-tree scanners: `size` (configurable byte cap), `zipbomb` (decompression ratio + entry count), `heuristic` (prompt-injection keyword scan on long user prompts only). The worst-wins aggregation (`Rejected > Uncertain > Clean`) is the registry's contract; the egress pipeline intentionally omits the prompt-injection scanner because LLM-generated data is not adversarial to itself. Gate G1's allowlist extends to `cmd/athanor/scanners/` so the ClamAV / YARA adapters can shell out to their respective binaries; a future contributor cannot add a new `os/exec` site in `internal/` without tripping the gate.
- **Egress pipeline (M4-T4).** `internal/airlock/egress` subscribes to the append-only event log for `category=artifact, event=accepted` rows, runs the egress scanner registry (size + zipbomb + clamav + yara — no prompt-injection), validates the export tree through `airlock/paths`, and copies a clean export to `<state>/workspace/exports/<project>/<artifact>-<sha12>/`. The exporter is best-effort and asynchronous; a crash between event append and export means the next Core boot re-exports on the next poll cycle (idempotent: the SHA-12 suffix is the content hash, so re-writing is a no-op). The same internal API (`/internal/v1/exports/<id>`) also serves the manual `athanor export` CLI subcommand synchronously.
- **Internet Gated Reader (M4-T5).** `internal/gateway` is the §21.5 *only* door between the Core and the public internet ([ADR-0017](docs/adr/0017-gateway.md)). The pure `Policy` decides: suffix-match allowlist with explicit `.` separator (so an allowlist of `wikipedia.org` does not match `evilwikipedia.org`), explicit-override `deny_list` (documented smell), DNS-rebinding guard refusing private/loopback/link-local/CGN/multicast/unspecified CIDR ranges via `net.DefaultResolver`, IDN fails closed. The `Client.Fetch` orchestrator layers on a per-host token-bucket rate limiter, a fixed deny-list header sanitizer (`Cookie`, `Authorization`, `Proxy-Authorization`, `X-Api-Key`, `X-Auth-Token`, `X-Secret` stripped by name; `User-Agent` set to a fixed Athanor UA), and a streamed response size cap that truncates at the cap and sets a `Truncated` flag (no failure). Every fetch appends one `network` event with the full outcome (`fetched` / `truncated` / `denied` / `private_ip` / `rate_limited` / `error`). The gateway is constructed at daemon boot via `cmd/athanor/gateway.go`; consumers (the M4-T7 tool envelope, the M6 credential broker) take the `Client` interface, not the concrete type, so a fake is substitutable in tests. ~30 `Test*` functions cover the policy corpus, the per-host rate limiter, the header sanitizer, the response cap, the pinned-IP dial (the §21.5 DNS-rebinding defense at the TCP layer), the `network` event shape, and the `NewClient` validation. Zero new dependencies at T5; Reader Mode (M4-T6) later adds the extraction deps (`codeberg.org/readeck/go-readability/v2`, `bluemonday`) — see the Reader Mode bullet below.
- **Reader Mode extraction (M4-T6).** `internal/gateway/reader.go` implements §21.5 responsibility 6 on top of the T5 Client: a fetched HTML response goes through `readability.FromReader` → bluemonday `UGCPolicy` sanitization → an in-house `renderMarkdown` pass → a prompt-injection scan, and comes back as markdown ready for an LLM prompt ([ADR-0018](docs/adr/0018-reader-mode.md)). `text/plain` passes through verbatim (still scanned); images/PDFs and absent Content-Types are refused (`ErrNotReadable`); a JS-only page with no main content is `ErrNoReadableContent` (the raw HTML is *never* returned as a fallback); an injection hit is `ErrPromptInjection`. `network.reader_mode_default: true` is effective — set it `false` to disable extraction (`ErrReaderDisabled`). Two new `network` events, `reader_mode_applied` / `reader_mode_rejected`, are audited per extraction. The renderer maps the sanitized tree to a closed markdown subset (headings, paragraphs, nested lists, http(s)-only links, fenced/inline code, blockquote, hr, tables) — deliberately no third-party markdown lib. The extraction deps are `codeberg.org/readeck/go-readability/v2` v2.1.2 (the maintained continuation of the deprecated go-shiori module; see the ARCHITECTURE §2 note) and `github.com/microcosm-cc/bluemonday` v1.0.27. ~25 `Test*` functions cover the hostile script/iframe/object/form corpus, the occlusion corpus, the text/plain path, and a real httptest fetch→extract end-to-end.
- **Gateway-backed tools (M4-T7).** `fetch_url` and `search_web` join the closed tool envelope (per-task override only — the Core default grants nothing). Both routes dispatch server-side through a `ToolGateway` adapter over the §21.5 Client + Reader; Job Pods run with `--network=none`, so the Core executes every fetch and the allowlist holds for every byte. ADR-0019 §3 closes a latent SSRF gap found during planning: redirects are now a bounded hop loop (max 5) inside `Client.Fetch` with per-hop policy re-evaluation, per-hop rate limiting, and per-hop pinned-IP dialing — an allowlisted host can no longer 302 the gateway anywhere. `search_web` is a configured `text/template` engine URL (`network.search_engine_url_template`, default empty → typed 501); the engine host gets no allowlist exemption. Tool responses are prompt material: raw bytes are never inlined (reader refusals degrade to `mode=raw` with empty markdown; injection-flagged content → 422), and a truncated extraction re-fetches once at a halved cap. The engine's research sub-step fetches the task's declared URLs before divergence and injects attributed markdown into every candidate (soft-fail per source; ADR-0019 §7 as amended). Demo: [docs/demo-m4-t7.md](docs/demo-m4-t7.md).
- **Adversarial security suite (Gate G4, M4-T8).** Four corpora attack the gateway and scanner and all run in CI: SSRF (every deny-listed CIDR at its boundaries, DNS rebinding across redirect hops, integer-host IP obfuscation refused at two layers, the production-wire guard regression ADR-0017 §4 promised), allowlist bypass (typosquat / userinfo / trailing-dot / scheme smuggling / CRLF / IDN — with positive controls pinning legitimate spellings, and per-denial `network` audit assertions), and content attacks (a 10-payload LLM-targeted injection corpus fail-closed through the Reader; a ~10 MiB gzip bomb truncated at the streamed cap; a redirect-loop bomb bounded by the hop cap). The corpus found and fixed two real scanner weaknesses on its first run (multiline flag on the role-reassignment pattern; base64 decode-evasion via chained padded blobs). Behavioral probes (gated `ATHANOR_RUN_INTEGRATION`) re-prove default-deny and allowlisted end-to-end fetch against the real internet. Demo: [docs/demo-m4-t8.md](docs/demo-m4-t8.md).
- **Container security suite (Gate G2, M2-T6).** A structural argv regression test in CI (`TestGateG2JobPodArgvCannotEscape`) blocks `--net=slirp4netns`, `podman.sock`, and host-FS bind-mount sources from ever entering the `podman run` argv. Five behavioral probes in `internal/jobpod/security_test.go` (gated by `ATHANOR_RUN_INTEGRATION`) bring up real hardened pods and assert the network, Ollama, podman socket, host FS, and credentials are all denied at runtime. Reference run 2026-08-30: all five probes pass. See [docs/demo-m2.md](docs/demo-m2.md).
- **M1 quality probe** ran 2026-08-26 with `gemma4:12b-mlx`; 5/5 acceptance-criteria adherence across text/code/document capabilities. Findings: [docs/probes/m1-quality-probe.md](docs/probes/m1-quality-probe.md).
- **M3-T2 per-task probe** in [`spikes/m3-t2-probe/`](spikes/m3-t2-probe/) — 5 code-capability goals covering every line in the §19.1 rubric (clean baselines prove the rubric does not fire spuriously; deliberately-broken goals prove it does). Findings land in `docs/probes/m3-t2-probe.md` after the probe runs.
- **MCE division + chunk store (M5-T2).** `internal/mce/division` divides files losslessly: tree-sitter for Go, Python, JavaScript, TypeScript/TSX, Rust, Java, Ruby, PHP, and Shell; structural headers for markdown/plain text, fixed-line fallback. The byte-partition property (P1–P5) is proven across 11 languages — Go boundary agreement **1.0000/0.8872**, reproducing the M5-T1 spike. `internal/mce` persists dormant chunks in SQLite (migration 0009) with deterministic content-derived IDs and a Dormant Index; reassembly through the store is byte-identical, and ingestion reads only through the §21.3 path-containment library. Dormant Index summaries use the `wide` persona at temperature 0.0 through a `Summarizer` seam whose LLM adapter lives in `cmd/` (the MCE package stays LLM-free). **M5-T3 adds the active/dormant swap**: `context_swap` joins the closed tool set, `Swap` loads the requested chunk byte-for-byte and returns the replaced chunk intact, and the active pointer is persisted so a restart resumes the same working set. The route is envelope-gated and Core-executed, and `internal/mce` still does not import `internal/llm`. **M5-T4 adds the KV-cache monitor**: every engine call is assessed *before* it is sent — strictly-`>` 85%/95% thresholds against the persona's `num_ctx` — and the outcome is audited as a `kv_cache_pressure` row (category `inference`). `warn` records and proceeds; `critical` force-evicts through a nilable `Evictor` seam and pauses when nothing is evictable; a prompt that cannot fit the window pauses the job with the §12.3 recommendation instead of being sent — Ollama truncates silently at `num_ctx`, so this is where "never silently truncates" becomes enforced per call. **M5-T5 adds the §10.5 context assembly priority queue**: every §11.2 section is priced per tier, a strict bottom-up ladder (7→6→5→4) decides which tiers survive — tiers 1–3 can never be evicted — and the emitted order stays §11.2's. The budget is the §10.4 critical threshold applied to the persona window; evictions persist per job in `system_state` so a restart does not resurrect them, and the ladder is the real `Evictor` seam. The MCE working set now reaches the prompt: the §10.1 active chunk renders as §11.2 §7, the Dormant Index as §11.2 §10 with the `context_swap` invitation, and the §11.2 §2 tool text is envelope-aware (it lists exactly the tools a task's `allowed_tools` grant, so the prompt can never promise a tool the server would refuse). Decisions: [ADR-0020](docs/adr/0020-division-strategy.md), [ADR-0021](docs/adr/0021-mce-chunk-store.md), [ADR-0022](docs/adr/0022-kv-cache-monitoring.md), [ADR-0023](docs/adr/0023-context-assembly-priority.md).
- **MCE compaction, retrieval, and repository indexing (M5-T6/T7/T8).** Temp 0.0 compaction is content-addressed (migration 0012 — the same input resolves to the same memo with no model call) with the §10.3 treatment matrix and a minimal §17.1 memory-consolidation daydream driver (M5-T6 — **Gate G5 closed**). `query_memory` is live: FTS5 `bm25()` fused with an in-Go cosine vector index by reciprocal rank fusion, mandatory scope isolation, and the `sqlite_fts5` build tag with a loud boot preflight (M5-T7, [ADR-0026](docs/adr/0026-memory-retrieval.md)). The **repository indexing pipeline** (M5-T8, [ADR-0028](docs/adr/0028-repository-indexing.md)) is the producer that fills `memory_embeddings` and the chunk store in production: `athanor index` / `POST /projects/{id}/index` walk a project's `repository_path`, divide each file, refresh Dormant Index summaries, and embed a bounded digest — incrementally, so an unchanged repository makes **zero** model calls on a second pass. A repository chunk is reachable via `query_memory` → `context_swap`; the §17.1 Repository Exploration action runs it while idle. **F5 ([ADR-0059](docs/adr/0059-automatic-working-set.md)) closes the M3-T7 finding-A gap:** the Dormant Index now unions the job's chunks with ranked, bounded project-repository chunks (FTS5 `bm25` over summaries, `context_engine.repository_index_limit`), so repository context reaches a normal job's prompt and is one `context_swap` away; optional tier-3 seeding is off by default. **M5 complete.**
- **DAG decomposition (M6-T1).** A goal can now be decomposed into a validated, dependency-ordered task DAG before execution ([ADR-0032](docs/adr/0032-dag-decomposition.md), [plan](docs/m6-plan.md)): the pure `internal/dag` package parses the `tall` persona's structured output and validates it deterministically (unique keys, resolved parent/dependency references, acyclicity with a topological order, and depth/node/leaf-coverage/budget bounds), while `internal/decompose` retries a parse or validation failure once with `main` and persists the accepted graph atomically through `project.CreateDAG` (no migration — the existing `tasks` columns carry it). `athanor goal decompose` and `POST /projects/{id}/decompose` expose it; `GET /projects/{id}/tasks` re-inspects a graph. **M6-T2 adds the dependency scheduler** ([ADR-0033](docs/adr/0033-dependency-scheduler.md)): migration 0017 installs the canonical §7.3 task lifecycle, `internal/scheduler` runs ready leaves in dependency order and blocks the descendants of a failure, and the daemon reconciles interrupted graphs at boot. `goal submit` decomposes-and-schedules only when `execution.dag_decomposition` is true (default off, preserving the single-task path). **M6-T3 adds the failure policy** ([ADR-0034](docs/adr/0034-task-failure-policy.md)): a failed task is retried up to `execution.max_task_retries` (or its own `budget.max_jobs`, whichever is tighter), then blocked — which blocks its descendants — after a re-decomposition attempt and HITL escalation; the concrete alternative-persona adapter is the deferred T3b item, so the current behavior is block-and-escalate with the seam in place; a cancelled job is terminal. **M6-T4 adds the HITL queue** ([ADR-0035](docs/adr/0035-hitl-queue.md)): a job can park in `awaiting_approval` and resume exactly where it left off, `athanor hitl list|approve|reject|defer` (and `GET /hitl` / `POST /hitl/{id}/decision`) drive it, and an unanswered request is denied on its TTL (default 24h). **`git_push` is HITL-gated** ([ADR-0036](docs/adr/0036-hitl-git-push.md)): `athanor push` only files a request — the remote changes on approval, never on denial. **M6-T6 adds CorrectionRecords** ([ADR-0037](docs/adr/0037-correction-records.md)): rejections and failures are captured with the §18.4 mandatory form, listed, and muted; M6-T7 injects them into prompts. **M6-T7 adds feedback injection** ([ADR-0038](docs/adr/0038-feedback-injection.md)): active corrections are ranked severity→scope→recency and rendered into prompt assembly position 8, with every injection audited (ids + tokens) and applied counts tracked. **M6-T8 adds a local web UI** ([ADR-0039](docs/adr/0039-local-web-ui.md)) at `http://127.0.0.1:7420/ui`: a dashboard with live phases and approvals, projects/artifacts/corrections (with diffs and the §18.4 rejection form), and a watch view with streamed tokens, interruption notes, and pause/resume/cancel/retry. The feedback loop is proven end-to-end (M6-T9): a structured rejection's rule appears in the next job's prompt for that project. **M6-T10 captures strategy** ([ADR-0040](docs/adr/0040-strategy-capture.md)): every job records a profile (from its persona plan) at start and an immutable outcome at end, ready for M6-T11's aggregation. **M6-T11 analyzes strategies** ([ADR-0041](docs/adr/0041-strategy-analysis.md)): deterministic cohorts yield proposed winning/losing insights that stay inert until a HITL-approved promotion, surfaced via `athanor strategy` and the Statistics panel. **M6 complete.**

### Honest standing of the dialectical loop

The multi-candidate dialectical loop is the system's most distinctive mechanism,
and it is **not** a proven quality win. On the bounded `eval/bench` corpus the
10-model closeout found **no consistent advantage over single-shot**; the loop's
value, where any appeared, was on harder or ambiguous tasks. The load-bearing
acceptance signal is **deterministic verification** — real tests, JSON Schema,
and declared structural checks — which decides code accepts without the LLM
judge (42/42 in the closeout). The LLM judge is reliable but weakly
discriminating and stays advisory. Statistical validation is scheduled for
0.0.x, on the frozen system. Evidence:
[docs/probes/gf4-closeout.md](docs/probes/gf4-closeout.md),
[docs/probes/m3-t7-quality-probe-results.md](docs/probes/m3-t7-quality-probe-results.md),
and the run summaries in [docs/probes/runs/](docs/probes/runs/).

### Milestone notes (M4–M7)

M4 (Airlock & Gateway) is done — T1 through T8: path containment, ingress pipeline, pluggable scanners, egress pipeline, Internet Gated Reader, Reader Mode extraction, gateway-backed tools (`fetch_url` / `search_web`), and the adversarial security suite. **Gate G4 closed** (adversarial suite green; research goal end-to-end on allowlisted domains — [demo-m4-t7.md](docs/demo-m4-t7.md), [demo-m4-t8.md](docs/demo-m4-t8.md)). **M5 (Multidimensional Context Engine) is complete**: the division-strategy spike ([ADR-0020](docs/adr/0020-division-strategy.md)), the division engine + chunk store + Dormant Index (M5-T2), the active/dormant swap + `context_swap` tool (M5-T3 — Gate G5's byte-exact arms), the KV-cache monitor with its 85%/95% triggers and floor-breach pause (M5-T4), and the §10.5 context assembly priority queue with its 7→6→5→4 eviction ladder, persisted per-job suppression, and the live MCE working set in the prompt (M5-T5 — Gate G5's assembly-priority arm), and Temp 0.0 compaction with its content-addressed determinism, the §10.3 treatment matrix, migration 0012 (`compacted_memory`), and the minimal §17.1 memory-consolidation daydream driver (M5-T6 — **Gate G5 closed**), and hybrid `query_memory` retrieval (M5-T7 — FTS5 `bm25()` fused with vector cosine by reciprocal rank fusion, migration 0013, the `sqlite_fts5` build tag, and the §25 closed set at 8 tools), and repository indexing (M5-T8 — migration 0014, the incremental `indexed_sources` manifest, `athanor index` / `POST /projects/{id}/index`, and the §17.1 idle exploration action) are done; decisions in [ADR-0021](docs/adr/0021-mce-chunk-store.md), [ADR-0022](docs/adr/0022-kv-cache-monitoring.md), [ADR-0023](docs/adr/0023-context-assembly-priority.md), [ADR-0025](docs/adr/0025-compaction.md), and [ADR-0026](docs/adr/0026-memory-retrieval.md). The vector half is a `VectorIndex` seam with an in-Go cosine implementation; the native sqlite-vec `vec0` accelerator is deferred to M7 packaging (ADR-0026 §2). **M7 (Endurance & Release)** is code-complete (Gate G7 human checkpoints pending) — M6 (Autonomy & Feedback) is complete (T1–T11): DAG decomposition and the dependency scheduler, failure policies, the HITL queue, HITL-gated `git_push`, `CorrectionRecord` capture/injection, strategy capture/analysis, and the local web UI all landed. T8 is the producer the earlier M5 features retrieve from; project-scoped chunks now enter the §11.2 §10 assembly automatically (F5, [ADR-0059](docs/adr/0059-automatic-working-set.md)); the model also reaches them via `query_memory` → `context_swap`. The M3-T7 quality-probe T-a/b/c measurement experiments and the M3-T5 git-on-accepted call site are tracked as M3 follow-ups in `ROADMAP.md` §7. `reader_mode_default` (effective since M4-T6) and `search_engine_url_template` (inert-but-declared until set) are live. Browser Mode remains deferred and will require HITL approval when it lands.

### What's deferred

Gate G7 human checkpoints (the combined validation soak, the fresh-install timing, and the §31.3 audit sign-off; soak acceptance by coverage per [ADR-0066](docs/adr/0066-release-scope-soak.md)), the remainder of M6 Autonomy & Feedback beyond M6 (the T3b alternative-persona re-decomposition adapter, real OS watcher, cloud-credential broker for §21.7, Browser Mode runtime for §21.6, full §27 Statistics/Memory Browser views, live-model DAG/quality-probe runs). Items specifically deferred from M3 are listed in `ROADMAP.md` §7 (the M3-T7-b/c quality-probe measurement backlog). The M3-T5 Git-as-undo call site landed in F3-T5 ([ADR-0030](docs/adr/0030-git-as-undo.md)). See [ROADMAP.md](ROADMAP.md) for the full plan and exit gates.

## Documentation

- **[ARCHITECTURE.md](ARCHITECTURE.md)** — the complete design: topology, object model, MCE, personas, dialectical engine, security, configuration reference, testing strategy.
- **[docs/](docs/)** — implementation notes ([SQLite setup](docs/sqlite-setup.md), [ADRs](docs/adr/), [known issues](docs/known-issues.md)). Linux/GPU hosts: [docs/linux-gpu.md](docs/linux-gpu.md).
- **[docs/contract.md](docs/contract.md)** — task contracts: the goal, workspace, deliverables, hosts, packages, commands, external actions, budget, acceptance checks, and the approvals a job needs before it starts. **[docs/learning.md](docs/learning.md)** — grounded experience capture, deterministic lessons, and why proposals are not automatic policy changes. **[docs/environment.md](docs/environment.md)** — detecting and installing a project’s dependencies through the package proxy.
- **[docs/chat.md](docs/chat.md)** — engine-routed chat scopes, commands, citations, and the CLI. **[docs/recipes.md](docs/recipes.md)** — capability recipes, the three-key gate, the ledger, API, and UI. **[docs/web-access.md](docs/web-access.md)** — the static/JS/browser ladder and its bounds. **[docs/pod-driver-protocol.md](docs/pod-driver-protocol.md)** — the Browser/Forge pod driver contract.
- **[docs/cognitive-operations.md](docs/cognitive-operations.md)** — the cognitive-operations catalog and the repertoire/learned-selection model ([ADR-0064](docs/adr/0064-cognitive-operations.md)).
- **[eval/bench/](eval/bench/README.md)** — the harder, deterministic-first benchmark corpus ([ADR-0061](docs/adr/0061-harder-benchmark.md)).
- **[spikes/](spikes/)** — throwaway validation code.

## License

Athanor is licensed under the [GNU Affero General Public License v3.0](LICENSE).
