# Changelog

All notable changes to Athanor are recorded here. Format: one line per
`M#-T#: <title>` commit, in reverse chronological order (newest first),
with a backreference to the gate test, demo script, or probe that
proves the change. The "Prior work" section below summarizes the
commits before this changelog was initialized (F6).

New entries are appended at the top. Do not rewrite history.

## Unreleased

### Failed plan visibility (2026-12-05)

- **Failed plan candidates are visibly non-selectable.** The all-plans
  switcher shows the status and error and only offers “Review this plan” for a
  ready candidate.

### Degenerate model output (2026-12-05)

- **Repeated model text is stopped.** The LLM client detects a phrase repeated
  ten times in the output tail and returns `ErrDegenerateOutput`, so a refusal
  loop fails the phase instead of streaming to the output cap.

### Airlock scanner stdin (2026-12-05)

- **YARA scans stdin through `/dev/stdin`.** YARA 4.x does not read a bare
  `-`; the adapter previously errored and marked every egress/ingress scan as
  rejected. The scanner now passes `/dev/stdin` and has a regression test.

### HTML documentation gate (2026-12-04)

- **HTML comments count as documentation for code deliverables.** The docs
  verifier accepts a real `<!-- ... -->` comment, so static HTML tasks no
  longer fail the documentation gate and loop through reflection.

### UI request context (2026-12-04)

- **Page chrome honors request cancellation.** The shared renderer reads the
  status strip and restart banner with the request context instead of
  `context.Background()`. The wrapping writer preserves SSE flushing and
  `http.ResponseController` unwrapping.

### Internal error hygiene (2026-12-04)

- **5xx responses no longer echo storage detail.** API handlers log the
  underlying error and return a generic `the Core could not complete this
  request`; the driver text stays in the log.

### Typed contract errors (2026-12-04)

- **Contract failures map to typed statuses.** A missing contract is 404, a
  validation problem or an unknown approval scope is 400, and an internal
  failure is a logged generic 500 instead of a substring match over error text.

### Strict contract authoring (2026-12-04)

- **Contract YAML and JSON reject unknown keys.** `athanor contract create`
  uses a strict decoder and `POST /contracts` uses `DisallowUnknownFields`, so
  a typo cannot silently drop a package, host, or command from the contract
  hash and its approval scopes. The documented example now nests packages under
  `environment.packages`.

### Task contracts, greenfield workspaces, and learning capture (2026-12-03)

- **Task contracts are a real approval gate.** `internal/contract` defines the
  workspace, deliverables, environment, hosts, packages, commands, external
  actions, budget, and acceptance checks; approvals bind to a content hash, and
  `StartTaskJob` refuses a task whose latest contract still has pending scopes.
  `athanor contract create|get|pending|approve|reject|events` and
  `POST/GET /contracts` expose it. `docs/contract.md` is the operator guide.
- **Greenfield repositories are scaffolded before the first job.** `project
  create -new` creates a Git repository on `main`, writes a deterministic
  Python baseline with a passing smoke test, and commits it, so a code task has
  a real test command instead of falling back to the judge. A guided
  repo-backed create also drafts a Task Contract from the goal, detected test
  command, capabilities, and sources; it stays pending until approved in the
  browser (`/ui/contracts`) or CLI.
- **Every terminal job leaves a learning record.** `task_experiences` captures
  capability, language, outcome, tests, candidates, repairs, cost, model roles,
  and operations; the engine writes it after the strategy outcome and before
  teardown.
- **Acceptance integrity.** Documentation and data-format passes are hygiene
  gates: they may reject, but only a completion verifier (tests, schema,
  declared checks) may accept. A code candidate with no test command can no
  longer be accepted on a docstring; `{}` no longer accepts an unschema'd data
  task.
- **Pod lifetime and dead-pod recovery.** The Job Pod supervisor is independent
  of the caller's phase context, and `Ensure` re-stages a stopped/failed pod.
- **Freeze covers every start path.** Task jobs, cycle drafts, scheduled
  templates, UI goal creation, retries, and intake all consult the kill switch.
- **Single-file code patches land at real paths.** An explicit file tree or
  `=== FILE: ... ===` marker commits at its repository path even when it is one
  file; raw source keeps the managed artifact namespace.
- **Chat containment and approval scope.** Repository search skips symlinks and
  uses the airlock path library; `/approve` is project-scoped and cannot approve
  another project's request or an external action from the global surface.
- **Deterministic lessons from real work.** `internal/learning` mines
  project-scoped lessons from `task_experiences` (minimum three samples),
  persists them as `proposed`, and exposes `athanor learn|lessons` and
  `GET /lessons`. Lessons are observations, not automatic policy changes;
  `docs/learning.md` explains the boundary.
- **Repair can search the repository.** `reposearch` provides a contained,
  symlink-safe search shared by chat and the engine's observation loop; the
  model can ask for a literal search before reading a file.
- **Project environments are prepared once through the package proxy.**
  `athanor env detect|setup` detects Python dependency manifests, installs into
  a host-visible `/env` directory through a `--network=none` setup pod and a
  loopback `socat` bridge to the policy-enforcing package proxy, and mounts the
  result read-only into later Job Pods with `PYTHONPATH=/env`. Setup requires a
  fully approved Task Contract for the project; a failed setup removes the
  partial environment. `docs/environment.md` covers the flow.
- **Interactive defaults.** `one_shot_first` is on by default and the repair
  observation loop reads up to four files instead of one.

### JS-rendered `/browse` chat command (2026-11-28)

- **Chat can use the isolated Browser Pod.** `/browse <url>` runs the
  `internal/browser` service over the Browser Pod runner and adds the extracted
  page as a cited `web` source. The URL must be HTTPS and on the configured
  network allowlist. A daemon without `ATHANOR_BROWSER_IMAGE` answers honestly;
  there is no host-browser fallback. The Browser Pod uses the private
  `network.sock` proxy and remains `--network=none`.

### Pod proxy sockets and runner wiring (2026-11-28)

- **The Core now starts two restricted Unix-socket forward proxies** under
  `<state>/run/proxy`: `network` (the gateway policy, for browser traffic) and
  `package` (the official registry allowlist, for forge installs). Sockets are
  0600 in a 0700 directory. `ATHANOR_FORGE_IMAGE` wires the forge Pod runner
  and builder; `ATHANOR_BROWSER_IMAGE` configures the browser Pod runner for a
  future `/browse` surface. Both pods remain `--network=none` and receive only
  the socket mount. A configured forge runs the real plan/consent/build path;
  no host networking or host build fallback exists.

### Package proxy policy and remaining chat commands (2026-11-28)

- **The forge package proxy has an explicit official-registry allowlist.**
  `recipe.NewPackageProxyPolicy` builds a deny-by-default gateway policy from
  the vendor registries and OS archives recipes use; an extra host is only an
  explicit operator addition. Tests cover PyPI/npm/NuGet/Debian and an
  unofficial denial.
- **Chat now exposes `/plan`, `/review`, `/recipe`, and `/approve`.** `/plan`
  shows the current task plan; `/review` shows the review queue; `/recipe`
  shows the pinned recipe or approved versions; `/approve` lists pending HITL
  requests and approves one only by explicit id. All are engine-routed; the
  model still never selects an operation.

### Shared pod egress proxy (2026-11-28)

- **One policy-enforcing forward proxy now serves the isolated pods.**
  `gateway.Proxy` handles absolute-form HTTP and `CONNECT`, evaluates the same
  policy/resolver as `Client.Fetch`, pins the resolved IPs, strips hop-by-hop
  headers, caps each response (64 MiB default), and audits every decision as a
  `network` event. The intended transport is a restricted Unix socket into a
  `--network=none` pod; the proxy does not MITM TLS or cache. ADR-0160.

### Browser extraction and forge pod seams (2026-11-28)

- **`internal/browser` defines the minimal web-extraction contract.** A closed
  action set (`navigate`, `wait`, `click`, `type`, `scroll`, `screenshot`),
  HTTPS host allowlist, 10-action / 2 MiB / 4 MiB / 120 s bounds, and
  always-close semantics. No `eval`, upload, download, credentials, or
  persistence. The Runner is a future `--network=none` Browser Pod with a
  Unix-socket gateway proxy; a nil Runner fails closed. ADR-0158.
- **`recipe.PodBuilder` defines the isolated forge builder.** It writes the
  generated Containerfile into a private work directory, passes a
  `BuildSpec{Network:"none"}` to a `PodRunner`, requires a complete SBOM +
  digest, and removes the context. The production runner (package proxy,
  SBOM/CVE/signing, image store) is not wired; nil fails closed and the forge
  route stays 503. ADR-0159.

### Reviewable forge plan (2026-11-28)

- **The exact Containerfile plan is visible before any build.** The recipe
  page renders the generated plan (or its validation error), and
  `GET /recipes/{id}/{version}/plan` plus `athanor recipe plan -id ... -version
  ...` return it. The local `-manifest` form still works for a file. Nothing is
  executed.

### Forge orchestration seam (2026-11-28)

- **The build path is now an explicit seam.** `recipe.Forge` loads a
  build-approved record, re-checks the build consent, renders the plan, and
  hands it to a `Builder`; only a complete SBOM + digest result moves the
  version to `built`. A nil builder fails closed, and
  `POST /recipes/{id}/{version}/forge` answers 503 until a safe builder is
  wired. `athanor recipe forge` is the headless equivalent. No build runs in
  this commit.

### Deterministic forge plan (2026-11-28)

- **A validated recipe now renders a safe Containerfile plan.** `recipe.ForgePlan`
  checks package name/version tokens against a shell-safe alphabet before they
  reach a RUN line, renders apt/dnf/apk/pip/npm/cargo/nuget installs, enforces
  a non-root user, and refuses tarball plans until the download/verify path is
  implemented. `athanor recipe plan -manifest recipe.yaml` prints the plan. It
  does not build or execute anything. ADR-0157.

### Project recipe pins drive the Job Pod image (2026-11-28)

- **An approved recipe can now be attached to a project and used for real.**
  Migration 0064 adds `project_recipes`; `recipe.Store.Pin` requires an
  approved version with a valid SBOM, digest, and image repository, and stores
  `Image@Digest`. The Job Pod lifecycle resolves the project pin before
  falling back to `job_pod.image`, and a resolver failure fails the pod start
  instead of silently running the wrong runtime. `GET/POST/DELETE
  /projects/{id}/recipe`, `athanor recipe pin|unpin|pinned`, and a pin form on
  the approved recipe page expose it. Pinning does not build, install, or
  update anything. ADR-0157.

### Project chat can start an explicit run (2026-11-28)

- **`/run <goal>` starts work from project chat.** It creates the goal/task
  through `project.SubmitGoal`, creates and enqueues the job through the same
  `firstuse.StartTaskJob` path the UI uses, and refuses when the daemon is
  frozen. It is an explicit user command, not a model action; the model still
  never chooses an operation. The reply links to the run.

### Workshop: explicit global project creation (2026-11-28)

- **The limited-write global surface is live.** `/ui/workshop` (and
  `athanor chat -scope workshop`) accepts `/new <goal>`, which creates a
  project from an explicit user command. The model still writes prose only;
  there is no model-proposed action. `/new` is refused in the read-only global
  scope, and project creation is a durable `projects` row with the inferred
  capability set, ready for the project's Chat tab.

### Recipe consent UI (2026-11-28)

- **The Recipes page makes the three-key gate visible.** `/ui/recipes` lists
  versions and `/ui/recipes/{id}/{version}` shows the manifest, the cited model
  review, the evidence/review hashes, the consent history, and the append-only
  audit trail. Build approval, use approval, rejection, and revocation are
  explicit forms with confirmation copy; there is no install control. A recipe
  cannot be use-approved before it is built, and each decision carries the
  stored evidence/review hashes.

### Recipe ledger API and CLI (2026-11-28)

- **The consent ledger has a governed surface.** `GET/POST /recipes`,
  `GET /recipes/{id}/{version}`, and the decision/build/revoke routes expose
  only the ADR-0157 transitions; `athanor recipes` lists versions and
  `athanor recipe propose|get|approve|reject|build|revoke` drives one version.
  The CLI reads the stored evidence/review hashes for a decision, so the user
  cannot silently bind an approval to different evidence. No route installs a
  recipe.

### Recipe consent ledger (2026-11-28)

- **Recipes now have a durable, gated ledger.** Migration 0063 adds
  `recipe_versions`, `recipe_consents`, and append-only `recipe_events`.
  `internal/recipe.Store` proposes a manifest with hashed evidence and a cited
  review, records separate build and use consents, refuses a consent whose
  hashes do not match the stored evidence, records the forge SBOM/digest,
  rejects a version, and revokes it. A built version cannot be used until
  `ValidateApproved` and both consents pass. ADR-0157.

### Capability recipe contract (2026-11-28)

- **A recipe is a pinned OCI image plus a typed manifest, not a plugin.** The
  new pure `internal/recipe` package defines the closed install-method set
  (`apt`, `dnf`, `apk`, `pip`, `npm`, `nuget`, `cargo`, `tarball`; no
  `script`/`curl | sh`), the official-source allowlist with label-boundary
  matching, proposal/approved validation (SBOM + image digest), the cited
  model review, and the two-stage consent model (build, then use). The
  three-key rule is explicit: engine pass, model advice, user consent. Brew is
  documented as a host installer, never a pod method. ADR-0157.

### Engine-routed chat (2026-11-28)

- **Chat without model-executed actions.** `internal/chat` routes each message
  through a deterministic, closed intent table, gathers numbered sources
  (project/task/artifact/job records, job events, repository files and a
  bounded search), and only then asks the model for prose. The model has no
  tool schema, no function calls, and no action envelope; it cites the
  engine's sources as `[S1]`. Global and project scopes are explicit; the
  first slice is read-only. `/fetch` is the static web rung: it uses the same
  gateway Client and Reader Mode pipeline as jobs (allowlist, DNS pinning,
  rate limits, header sanitization, response cap, injection scan), while the
  chat package itself imports no HTTP client. Migration 0062 adds
  conversations/messages/sources/citations; `GET/POST /chat/*`, `/ui/chat`,
  `/ui/projects/{id}/chat`, and `athanor chat` share the service. A gate test
  proves the chat layer imports no execution surface. ADR-0156.

### Pod evidence retention and honest tool limits (2026-11-27)

- **A deleted pod no longer takes its test/lint evidence with it.**
  `tool_results` stores exit code, bounded stdout/stderr, truncation flags,
  command, candidate, and duration for `run_tests`, `lint`, and
  `execute_code`; the key is idempotent on `(job_id, step_key)`. Pod teardown
  now records `pod_started`, `pod_snapshot` (HEAD:tree), a bounded
  `pod_workspace_manifest`, `pod_log_tail`, and `pod_stopped`.
  `execution.tool_wall_time` defaults to 15m and is still capped
  by the evaluating phase budget, replacing the hidden hard 5m tool cap.
  ADR-0155.

### Bounded read-only observation loop (2026-11-27)

- **A code repair can inspect more than one file, one at a time.** The
  observation path now loops up to `execution.policy.observation_steps`
  (default 1; 0–8) and each read is a durable `job_steps` record. Only
  `read_file` is reachable; duplicates, empty paths, parse failures, and budget
  exhaustion end the loop. The default cost and behavior are unchanged.
  ADR-0154.

### Durable step ledger (2026-11-27)

- **External side effects have an idempotency boundary.** Migration 0060 adds
  `job_steps` (`(job_id, step_key)` unique, state, result, attempts);
  `jobstate.BeginStep`/`FinishStep`/`FailStep`/`RecoverSteps` own it. Boot
  recovery marks running steps `uncertain`; a done step is reused, not
  repeated. The Git-as-undo commit is the first integrated effect: a resumed
  job sees the done commit and skips the duplicate. ADR-0153.

### Interactive inference accounting (2026-11-27)

- **Assist, discovery, planning, and architect calls now count against the
  horizon window.** Migration 0059 adds `budget_interactive_spend`;
  `budget.Ledger.SpendInteractive` records kind/project/model/tokens/wall, and
  `committedIn` includes it so background admission and `Status` see the same
  total. The calls remain operator-initiated and are not blocked by the
  background reserve. ADR-0152.

### CI browser smoke (2026-11-27)

- **The first-use UI now has a browser-level smoke.** `e2e/` is a CI-only
  Playwright project; `scripts/e2e-core.sh` boots the built Core Pod and points
  it at `/ui/welcome`. The first flow checks the welcome page, the guided
  project form's `goal` field, and the absence of the retired `archetype` and
  `test_command` fields. Node/Playwright are not product dependencies; the CI
  job is non-blocking until it has one green run. ADR-0151.

### Experiment ledger (2026-11-27)

- **Arms now have their own evidence ledger.** `migrations/0058` adds
  `experiment_runs` (kind, subject/shadow job, arm, model, tokens, wall, score,
  accepted, result, details); `internal/experiment` records and summarizes it.
  `GET /experiments` and `athanor experiments` expose recent runs and a
  deterministic per-arm summary. The ledger is read-only from the product
  surface; shadow execution is gated on the durable-step/non-accepting-job
  work so a counterfactual cannot accept or commit. ADR-0150.

### Intake and Plan Studio integrity (2026-11-27)

- **A plan revision cannot target another project's candidate.** The planning
  service checks candidate ownership before saving or applying a revision, and
  the store rejects a zero-row candidate update instead of inserting history
  for a mismatched session. Regression tests cover both paths.
- **Direction selection deduplicates ids.** A repeated or blank option id is
  ignored before the one-to-three selection is persisted, so a crafted form
  cannot record the same direction twice.
- **Approved goal text is capped by runes.** `intake.boundedGoalText` preserves
  UTF-8 at the 500-character goals-table bound; a multibyte test pins it.

### Quality and cost telemetry (2026-11-27)

- **Terminal jobs now have a read-only cost/quality projection.** The new
  `internal/telemetry` package joins immutable job, event, outcome, evaluation,
  and artifact rows into one report: tokens by phase and model, wall time,
  accepted-new vs accepted-previous, grounded score, and the process verdict.
  It never writes, never calls a model, and never changes acceptance. The
  report is live at `GET /metrics?hours=N`, `athanor metrics`, and the
  Statistics view; `telemetry.enabled` controls exposure without stopping the
  audit. This is the measurement foundation the 0.0.x compounding loop and
  auto-tuning will read. ADR-0149.

### Intake authoring, Plan Studio, and artifact integrity (2026-11-22)

- **The guided intake is the canonical New project flow.** The goal field's
  refine/revert/model controls moved above the field, sources are a validated
  URL/local-path row editor, and the top-bar action opens the form rather than
  the separate conversation path. Auto now names the model it will use.
- **Directions have a horizon and can be composed or queued.** Discovery asks
  for 4–6 first-slice directions, separates `initial` from `later`, supports a
  lead plus up to two companions, and stores unselected directions in a project
  backlog. Migration 0056; ADR-0147.
- **Plan Studio keeps every plan and every revision.** Plans remain visible as
  cards, the selected plan is editable task-by-task, per-field Refine covers
  plan/task fields, a bounded plan editor proposes revisions, and approval
  targets a revision. Migration 0057; ADR-0147.
- **Project intent is editable from the studio.** Goal, name, repository,
  limits, and sources use the same validated editors; changing goal, limits, or
  sources clears stale directions and plans.
- **Artifact candidates are no longer deliverables.** A hard `data-format`
  verifier requires JSON even without a schema, a narrow narration guard rejects
  planning preambles, candidates show their job state and evaluation instead of
  “How to use it”, and only accepted artifacts can be reviewed. Migration 0055;
  ADR-0148.
- **The Library defaults to accepted deliverables** with Candidates, Rejected,
  and All filters; the project page has the same split.

### Project intake: limits editor and refine-model control (2026-11-22)

- **Project intake is two-column and one valid form.** The stepper moved to a
  rail, the form fills the main column, and source access uses `formaction`
  instead of nested forms, so Generate directions submits correctly and keeps
  unsaved edits. Intake also warns when no configured model is installed and
  disables generation with a link to the Models step.
- **Limits are individual rows.** Each limit has its own refine and delete
  control; a blank draft row runs a coherence/adherability check before adding.
  The server accepts repeated `limits` fields and still reads the legacy
  `boundaries` textarea. [ADR-0105 addendum](docs/adr/0105-field-authoring-assist.md).
- **Refine model is selectable.** Every refine bar has an `Auto`/installed-model
  selector, persisted in the browser; the server validates the choice against
  the installed chat catalog.

### Coverage floors for the runtime surfaces (2026-11-22)

- **`cover-check` now guards `intake`, `planning`, and `readmodel`.** Floors are
  conservative (measured − ~3 points): intake 54, planning 50, readmodel 71;
  `ui` rose to 67 and `assist` to 79. `internal/ci` now fails on a floor that
  names a missing package. The new tests cover intake's plan/stage/run paths and
  every read-model query.

### Concurrency load evidence (2026-11-22)

- **Admission is measured, not assumed.** `make test-load` runs 12 jobs at a
  fixed 4-slot cap with exactly-once terminal assertions; `scripts/load-concurrency.sh`
  is the host diagnostic. Four jobs at 1 vs 4 slots completed with zero lock
  errors; wall time moved 67.1 s → 63.8 s because inference is serialized.
  `max_concurrent_jobs` is an overlap ceiling, not a throughput multiplier.
  [Report](docs/probes/concurrency-load.md).

### Persistence-error audit (2026-11-22)

- **A state-changing write cannot be silently discarded.** A focused AST gate
  fails on blank `AppendEvent`/`ExecContext`/`Put`/`Transition`/`Save` calls;
  the real sites now log with their job/session/project. `Close`, `Rollback`,
  and response writes remain legitimately ignored. [ADR-0146](docs/adr/0146-persistence-error-gate.md).

### UI read-model boundary (2026-11-22)

- **The UI no longer speaks SQL.** Dashboard counts, run history, search,
  memory, and runtime inspection reads moved to `internal/readmodel` and the
  owning repositories; `system_state` access moved to `internal/store`. A
  structural gate forbids `database/sql` and `.DB()` in `internal/ui`.
  [ADR-0145](docs/adr/0145-ui-read-model-boundary.md).

### Legacy config removal (2026-11-20)

- **The project archetype is gone.** Migration 0054 rebuilds `projects`
  without the `archetype` column; `project.Project.Archetype` and the API's
  `archetype` field are removed. Capabilities are the only project shape.
  Strategy/evidence queries read the primary capability from
  `capabilities_json` (falling back to the strategy profile's recorded
  archetype for old rows).
- **Dead knobs are gone.** `recovery.*`, the `security.*` scan toggles,
  `limits.max_total_recoveries_per_job`, `agent.max_proactive_tasks_per_day`,
  `power.daydream_max_concurrent`, `context_engine.research_floor`,
  `strategy_analysis.insight_expiry_days`,
  `execution.policy.verifier_min_fraction`,
  `execution.policy.min_anchor_agreement`,
  `airlock.prompt_injection_*`, `network.browser_mode_requires_approval`, and
  `backup.include_workspace_metadata` were parsed but never enforced. They are
  removed from the struct, the example, and the validation surface; a config
  that still carries them is no longer a supported shape. Scanning remains
  always on, and the backup snapshot remains database-only.

### Capacity-limited concurrency (2026-11-20)

- **Hardware is the scheduler.** `limits.max_concurrent_jobs` and
  `limits.max_concurrent_llm_calls` now accept `0` (use the measured capacity
  plan) or `1..100` (an explicit ceiling). The power profile no longer silently
  throttles interactive work to one job; `Lite` and `Stopped` remain the
  explicit user modes that do. The capacity planner now builds a multi-model
  plan from every eligible model, prefers it over one homogeneous group at
  equal slots/context, and the zero-value plan ceiling is 100 rather than 1.
  The swarm context ceiling defaults to 32k instead of an arbitrary 8k. The
  benchmark instrument stays v5.
  [ADR-0144](docs/adr/0144-capacity-limited-concurrency.md).
- **Per-model call leases and residency.** Lane admission bounds jobs; a second
  lease bounds concurrent calls per resident model group, and an unnamed model
  gets one conservative slot. Selection polls Ollama `/api/ps` and prefers a
  resident model on a near-tie.
- **Fair queueing across projects.** With several projects waiting, a project
  gets at most its share of the available slots; priority still orders within
  that share, and aging prevents indefinite starvation.

### Operator workbench (2026-11-17)

- **One daily surface.** `/ui/projects/{id}/workbench` shows the latest accepted
  artifacts, declared sources and allowlist status, project egress grants with
  revoke, the coverage ledger by namespace, and scheduled triggers with
  timezone and next run. [ADR-0143](docs/adr/0143-operator-workbench.md).
- **Global allowlist write-back.** A disallowed source offers "Add to global
  allowlist"; the config writer preserves comments, validates the result,
  writes a backup atomically, and marks a restart required. The running gateway
  keeps its old policy until the Core restarts.
- **Grant revoke is project-scoped.** A cross-project grant id is a 404.
- **External-derived artifacts are labeled.** An artifact whose job fetched
  research sources shows "External-derived: N fetched source(s)" on its page;
  the daily-news export still works, while the operator can see that the
  output is grounded in external bytes rather than the model's own knowledge.

### Engine access requests (2026-11-17)

- **A denied research fetch files a request.** One `network_access` HITL
  request per (project, host) is created when the gateway denies a source;
  approval creates a 30-day project grant. This is the agent half of ADR-0139,
  live at the phase boundary.

### Daily news: feeds, coverage, and local-time schedules (2026-11-17)

- **RSS/Atom/RDF feeds are readable.** The Reader's content-type gate accepts
  `application/rss+xml`, `application/atom+xml`, `application/xml`, and
  `text/xml`, normalizes the feed to a bounded item list (50 items, sanitized
  summaries), and returns `mode=feed`. The same injection scan and audit path
  apply.
- **A coverage ledger enforces no-repeat.** `coverage_items` (migration 0052)
  records what a retain block covered; the next compile adds those ids as
  forbidden under `New`, so a repeat is a deterministic verifier failure.
  [ADR-0141](docs/adr/0141-coverage-ledger.md).
- **Schedules are local time.** `triggers.timezone` (migration 0053) makes the
  cron fields local while `next_run_at` stays UTC; the new-cycle form defaults
  to the server's local zone and shows the timezone on the project page.
  [ADR-0142](docs/adr/0142-timezone-aware-schedules.md).
- **News template carries the contract.** The synthesize block declares
  `coverage_namespace: news`; the retain block writes the fenced coverage JSON.

### Engine-driven research discovery (2026-11-17)

- **`search_web` is live in the loop.** A research block's `queries` config
  compiles to a `SEARCH QUERIES:` list; the engine runs up to three through
  the gateway, dedupes the hits with explicit URLs, and fetches them under the
  same policy. With no explicit query and the search profile configured, the
  block searches its own title + goal once.
  [ADR-0140](docs/adr/0140-engine-driven-research-discovery.md).
- **Research is tool-gated.** Only a task whose envelope grants `fetch_url`
  runs the sub-step; synthesize/verify/retain no longer refetch the project's
  sources.
- **The typed edge carries data.** A research/fetch task reads its upstream
  block's accepted output and extracts URLs from it, so `research -> fetch`
  is a real handoff. The audit rows separate `research_search`,
  `research_source`, and `research_fetch`.
- **Canvas.**
  Research blocks gain a "Search queries (one per line)" inspector field.

### Two-level network policy and URL-base grants (2026-11-17)

- **Global + project policy.** Precedence is global deny > project deny >
  project grant > global allow > default, with the private/metadata guard
  always last. Grants are `scheme://host/path-prefix`, exact-host, optionally
  expiring, and stored in `network_grants` (migration 0051).
  [ADR-0139](docs/adr/0139-two-level-network-policy.md).
- **Approval creates access.** A `network_access` HITL request now creates a
  project grant on approval; the UI's project-page request writes the grant
  payload instead of telling the operator to edit config and restart.
- **Built-in profiles.** `network.profile` selects `local-only` (default),
  `research` (search engines + common research/docs sources), or `custom`. The
  profile merges with explicit allow/deny lists and never disables the guard.
- **Local blocklist.** `network.blocklist_path` reads host/IP/CIDR entries at
  boot; no threat intel is downloaded. Host entries join the deny list, IPs
  are checked against the resolved addresses.
- **Scoped fetch.** The internal API stamps the authenticated job ID on the
  request; the gateway resolves the job's project and active grants and calls
  `FetchScoped`, so redirect hops stay inside the same scope.
- **Pod scope hardening.** The scope-isolation gate now checks every
  scope-carrying field, not just `Scope`; `query_memory` rejects a
  `project_id` that is not the caller's own project.

### Contained source layer (2026-11-17)

- **One reader, one containment path.** `internal/source` loads declared
  source files and the news wire through `airlock/paths` (`OpenNoFollow`,
  symlink refusal, per-file/total caps) and returns a manifest of loaded and
  skipped sources. `firstuse` and `engine/contextasm` no longer call
  `os.ReadFile`; a structural gate keeps it that way.
  [ADR-0138](docs/adr/0138-contained-source-layer.md).
- **Visible failures.** A missing, binary, oversized, or symlinked source is a
  named skip instead of a silent omission.
- **Deterministic text.** Loaded sources are sorted and hashed; the prompt
  rendering goes through the ADR-0137 untrusted block.

### Untrusted content and instruction hierarchy (2026-11-17)

- **Provenance at the prompt boundary.** Fetched sources, local sources, the
  news wire, and upstream block output now render through
  `prompt.Untrusted`, which labels the text as data, names its source, and
  strips delimiter spoofing. The static system prompt states the authority
  order (system > operator/project/task > tool results/external content).
  [ADR-0137](docs/adr/0137-untrusted-content-and-instruction-hierarchy.md).
- **Token accounting is additive.** `EstimateTokens` counts ASCII bytes at
  4/byte and non-ASCII runes at one token each. A single em dash no longer
  inflates an ASCII-heavy prompt ~4x, so the §10.5 ladder and §10.4 gate agree
  about the same text.
- **UI structure.** `internal/ui/ui.go` is split by surface (dashboard,
  projects, watch, artifacts, render, diff) and the route table is pinned by
  `internal/ui/routes_test.go`.

### v5 is the 0.0.0 benchmark (2026-11-11)

- **Release line.** v5 is the instrument 0.0.0 is gated on; if v5 cannot meet
  its release-blocking gates, v6 becomes the 0.0.0 instrument. v2/v3/v4 are
  historical. [ADR-0136](docs/adr/0136-v5-grounded-agency-benchmark.md).
- **Utility is component-gated.** The "90% of five tasks" aggregate was a 5/5
  perfection gate that could not be statistically established at n=5. The claim
  is now briefs 2/2, tuning news 2/2, held-out day2 1/1, and completion 5/5.
- **Ghost claims removed.** `operations` (no tasks), `recovery` (G7/24h soak),
  and `grounding` (needs a closed-book arm) are not v5 claims. `cost`,
  `mechanism_coverage`, and `reliability` (pass@1/pass@2) are computed.
- **Judge roles split.** The in-loop security judge and the blind pairwise
  quality panel are separate; the panel admits only anchor-qualified judges.
- **Evidence reconciled.** `docs/probes/runs/bench-v5-20261111-merged/` merges
  the post-fix safety/memory/cycle reruns; the stale reports are explicitly
  superseded. `make bench-v5-verify` recomputes a report from committed rows and
  fails on a stale number, a moved digest, a ghost claim, or missing provenance.
- **Retention claim.** ADR-0127 is implemented in `internal/retention` and
  wired at `cmd/athanor/retention.go`; the known-issues ledger now says so.
- **Corpus checks.** `make corpus-check-all` covers v1/v2/v4/v5, and the v1
  manifest excludes every nested version.

### Project intake — one intent, two decisions (2026-11-09)

- **One required field.** A guided project is created from the goal; name,
  repository, boundaries, and sources are optional context on the project. The
  brief form, `project_briefs`, `project_briefs.status`, project-level
  acceptance criteria, and the duplicate brief goal are gone (migrations
  0045/0046/0047).
- **Inferred on-ramp.** Repository-backed code goals plan directly in one
  call; prose and exploratory goals get a direction portfolio. The operator
  can override the choice, which is stored on the project.
- **Compact directions.** A direction is outcome, method, and check, plus
  optional scope, risks, and assumptions. The old problem/approach/deliverable
  split is merged.
- **One state machine.** `internal/intake` owns stage derivation, async
  generation runs, selection, and approval. The UI no longer writes intake SQL;
  the HTTP API exposes `GET /projects/{id}/intake`, intent updates, direction
  and plan generation, selection, and approval.
- **Shared pre-index.** Approval waits for one single-flight repository pass
  through the UI's index coordinator, so a UI-started background index and an
  API-driven approval cannot duplicate work or start the first job blind.
- **Resilient seed collection.** A model that returns one or two seeds instead
  of three no longer fails the plan run; missing stances get a bounded
  single-stance seed call, and malformed objects are dropped without
  discarding the usable seeds. Test: `TestGenerateRepairsMissingSeedStances`.
- **Evidence.** `project_created`, `intent_updated`, `onramp_overridden`,
  `direction_selected`, and `plan_approved` join the audit stream.
- ADR-0132; tests: `TestStageDerivesEveryTransition`, `TestInferOnRamp`,
  `TestApproveSelectedPlanCreatesGraph`, `TestNewProjectRequiresOnlyGoal`.

### Iterative field refinement (2026-11-08)

- **The wand is pass-based.** A goal field refines one bounded layer per click:
  outcome/input/output first, then the operational method, then optional detail
  and tightening. `project.goal`, `brief.goal`, and `goal.submit` carry an
  explicit sufficiency list; criteria and notes keep the tighten-only policy and
  never gain permission to invent requirements.
- **Facts and bounded intent are separated.** The editor may infer one low-risk,
  reversible detail per pass about generic method, input source, sequencing,
  output form, or quality check. Specific facts, URLs, names, numbers, dates,
  audiences, and hard constraints remain forbidden. Every inference is
  disclosed in `added_assumptions`.
- **The field decides when it is done.** The pass ceiling is the number of
  mandatory dimensions plus two polish passes. A telegraphic origin (under
  twelve words or containing `etc`) cannot become Idealized on the first pass;
  one forced improvement runs first. “Idealized — text unchanged” is returned
  only after the coverage is present and a forced pass finds nothing safe to
  add, and the UI caches it until the field is edited or reverted.
- **The browser carries the pass state.** `app.js` sends `pass`, `origin`, and
  `prior_assumptions`, displays the pass number, resets on manual edit or
  Revert, and stops calling the model once the field is idealized. The old
  “this field is complete and ideal” copy is gone.
- ADR-0105 carries the third amendment; tests cover the two-click news-report
  example, forced improvement, idealization after the minimum pass, the
  non-layered contract, and pass clamping.

### Onboarding contract + planning pipeline (2026-11-08)

- **Direction is a work contract.** Six required fields — problem, scope,
  approach, deliverable, and check, plus the title — with optional risks and
  assumptions. The audience-first fields (`one_liner`, `domain`, `focus`,
  `audience`, `need`, `format`, `availability`, `first_deliverable`,
  `first_check`, evidence) are gone from the prompt, model, store, UI, and
  docs; migration 0042 backfills existing rows into the new fields and drops
  the old columns.
- **Planning is one seed call plus three expansions.** The seed call returns
  three compact scaffolds, one per stance (smallest verifiable slice, deepest
  coverage, lowest-risk sequence); three expansion calls turn each seed into a
  complete plan, once each, with one bounded repair retry per call. The model
  chosen by the seed call is pinned for the run. The run persists its stage,
  prompt/response size, output tail, token count, heartbeat, and per-plan
  status; a restart marks an orphaned run interrupted immediately, and a
  failed expansion leaves the other plans usable. Migration 0043 adds the
  columns.
- **Plan approval validates a DAG.** Expanded tasks carry explicit keys and
  dependency edges; approval rejects duplicate keys, unresolved references,
  cycles, and missing acceptance criteria before creating tasks, and refreshes
  the project's inferred capabilities.
- **Guided create has no placeholder task.** A UI/API create without
  `start: true` leaves the first task graph to the approved plan; the classic
  direct path is explicit (`-start` on the CLI, `start: true` in the API).
- **Project priority.** `critical|high|medium|low` is stored per project and
  exposed in the create UI, API, and CLI. At most one project is critical (a
  new critical demotes the previous one to high). The queue dispatches by
  priority with 30-minute aging that never promotes to critical; it does not
  preempt a running job.
- **The classic interview is retired.** The UI page, API routes, package,
  templates, and `project_interviews` table are removed (migration 0044). The
  brief, portfolio, and approved plan are the single onboarding path.
- **Back navigation.** The step rail links back to the brief and directions,
  and the plan step can return to directions without losing the selected
  direction. A failed or interrupted plan is immediately retryable.

### Project initialization cleanup (2026-11-08)

- **Discovery is resilient to one bad direction.** A direction missing a
  substantive field is dropped by name rather than rejecting the whole
  portfolio. A portfolio of four complete directions is accepted, and the
  service makes one bounded repair pass with the rejection reason when
  validation still fails. The prompt requires non-empty keys and at least four
  complete objects. (The field list was replaced later the same day by the
  six-field contract above.)

- **Human cost and time removed.** A discovery direction no longer carries
  `setup_cost_usd` or `time_to_first_deliverable_days`, and the prompts no
  longer ask for either. Athanor runs locally under its own budget; those
  numbers had no meaning.
- **Ungrounded signals removed.** Discovery options no longer carry
  `confidence`, `skills_required`, `alternatives`, or a synthetic `scores`
  map; AI plans no longer carry `confidence` or a deterministic `score`.
  Migration 0041 drops the columns. The old portfolio score rewarded fewer
  disclosed risks and more invented evidence; the plan score rewarded task
  count, criteria count, risks, assumptions, description length, and
  self-confidence. The operator now chooses from the content.
- **Validation tightened.** A direction now requires a need, format, first
  deliverable, and first check; the 16-option bound is actually applied
  (previously it was truncated locally and ignored); the model's order is
  preserved instead of being re-ranked.
- **Deterministic plan criteria.** Every fallback task now carries an
  acceptance criterion, and a missing brief-success field falls back to the
  direction's first check, so approval cannot create a leaf task with no
  criteria.
- Docs and ADR-0094/ADR-0097 carry dated amendments; the README, first-use,
  0.0.0 plan, and UI/UX docs no longer describe "scored directions" or
  "30-day plans".

### Qualification reliability (2026-11-08)

- **Resume after a Core restart**: opening the qualification step resumes the
  depth the operator already chose, from the completed cases. The persisted
  running flag is still cleared at boot, but the step no longer silently stops.
- **No stale-run reset**: a long Complete screen is no longer treated as stale
  after two hours and wiped. Only an explicit "run again from scratch" discards
  evidence; a changed pool prunes only models that left the pool.
- **Infrastructure errors are not wrong answers**: a timeout, refused
  connection, or missing model stops the run with a visible error and leaves
  the case pending. The case timeout rose from 45 s to 5 min for cold loads.
- **Single qualifier**: `/ui/setup` now drives the same pool qualifier as the
  welcome step and shows the measured ranking, instead of running a second
  two-role worker that shared and corrupted the same state. The obsolete
  routing-proposal table is gone; persona editing remains.
- **Stop/start handoff**: Stop followed immediately by a depth choice waits for
  the cancelled worker instead of being refused as "already running"; the
  worker is panic-contained and releases its model on stop.
- **Inference ownership**: the screen waits while any job can call Ollama
  instead of evicting the job's resident model, and the progress panel says so.
- **Live progress truth**: progress is computed from the selected plan and the
  current pool, not from a raw result count that could exceed the total.
- **Applying personas restarts the Core** in the welcome flow, so the running
  process and the written config cannot disagree. A qualification interrupted
  by that restart resumes on the qualify step.
- **Task lifecycle on restart**: every non-scheduler job start now marks a
  pending/ready task running in the same transaction as the job insert
  (`firstuse.StartTaskJob`), so a completed job can no longer leave its task
  pending for the boot reconciler to run again. `Scheduler.Reconcile` settles
  legacy pending tasks from their latest job and adopts an unfinished job
  instead of starting a duplicate. This removes the phantom "planning" job that
  appeared after a Core restart and competed with qualification for the model.

### Engine layering (2026-11-07)

- **Engine split** (ADR-0131): `internal/engine` now keeps lifecycle, wiring,
  model selection, and the LLM `call` gateway; the seven §13.1 phases live in
  `internal/engine/phases`, acceptance decisions in
  `internal/engine/acceptance`, context assembly in
  `internal/engine/contextasm`, repair policy in `internal/engine/repair`, and
  per-job scratch in `internal/engine/jobstate`.
- **Enforced direction**: `internal/gate/gate_engine_layers_test.go` forbids a
  subpackage from importing the root, keeps the database in `jobstate`, and
  keeps `phases` wired only by the engine root.
- **Behavior-preserving**: public `engine.*` context types are aliases; the
  only signature change is `engine.New(Deps)`; no schema, config, event-name,
  or acceptance-rule change. `call` stays in the root, so audit ordering and
  lifecycle transitions are unchanged.
- **Adjacent corrections**: `project.CapabilityFor`/`ContextDemand` replace the
  duplicated resolver; `toolenvelope.CandidateFiles` is shared by the verifier
  and git-as-undo; `prompt.CodeInstruction` is shared with repair;
  `DEVELOPMENT.md` now lists all sixteen direct deps and the required
  integration job.

### Capacity, runtime evidence, and language breadth — 2026-11-07

- **Capacity planner** (ADR-0124): `internal/capacity` is the pure source of
  truth for solo/swarm plans, per-job context targets, coverage, degraded
  modes, and mission lanes. It handles one-model machines, missing
  wide/tall roles, no embedding model, no cross-family judge, no Job Pod
  runtime, and small Podman VMs. Swarms only accept tasks smaller than the
  machine's solo capability, with a relative rule and a mission p75 guard.
- **SQLite read pool** (ADR-0125): one writer connection with
  `_txlock=immediate` plus a read-only pool; reads proceed during writes,
  writes stay serialized. `Store.ReadDB()` exposes it; event queries use it.
- **Runtime evidence** (ADR-0126): benchmark runs write `run.json` with
  runtime, Core image/digest, Ollama version, model digests, policy, slots, and
  revision. `report -headline` refuses non-Core-Pod evidence; host runs are
  `bench-host-smoke` and labeled diagnostic. `scripts/bench-core.sh preflight`
  proves host-Ollama reachability, state, `/bench`, and the Podman socket.
- **Division languages** (ADR-0128): TypeScript/TSX, Rust, Java, Ruby, PHP,
  and Shell join Go/Python/JavaScript. Six ratified tree-sitter grammars; the
  P1–P5 corpus spans ten languages and repository indexing picks them up
  automatically.
- **Documentation consistency gate**: ADR references, superseded phrases, the
  closed tool set, and the config example now fail the build when they drift.
- **Adaptive context planning is wired**: `context_engine.context_policy:
  adaptive` activates `internal/capacity` inside the engine. Planning and
  judgment no longer inherit the repo floor; generation/synthesis use the
  demand floor; a planner failure pauses with a `context_plan_failed` audit.
  The default remains `archetype`, so the frozen v2 behavior is unchanged.
  The adaptive floor also reaches model selection, so a short code task can
  choose a small-context model before the window is planned. When a measured
  audit is present, lane admission (solo/pods/light) bounds concurrent jobs;
  without one, the aggregate cap remains.
- **Qualification categories and balanced chunks** (ADR-0129): `repair`,
  `longctx`, `operation`, `planning`, and `calibration` join the pool ranking
  as separate capabilities. The screen offers three depths: Minimal (32
  cases per model, two per capability), Balanced (the 80-case standard
  ladder), and Complete (the 119-case deep ladder). Runs proceed in 30-case
  blocks for every model and score only cases every model completed. Balanced
  is the default choice; nothing runs until a depth is chosen, and a running
  screen can be switched. The run is resumable.
  Benchmark provenance is `eval/qualification/categories.yaml`;
  `make bench-anchor-core` runs the real 12-task v2 anchor subset.
- **Functional roster and capability trust** (ADR-0130): the first-use
  “best small/medium/big” cast is replaced by five functions: Worker,
  Architect, Scout, Screener, and Second opinion. Selection uses measured
  quality, a sample-weighted Wilson lower bound (the trust floor), context,
  decode speed, resident cost, and family independence; the Worker and Scout
  have explicit relative-size rules.
  The UI also shows the best and runner-up per capability, sample counts, and
  the models worth trying next. Qualification records tokens/sec from Ollama's
  eval counters, and architecture-only catalog families are replaced by the
  model-name base for lineage checks. The engine's automatic exploration
  budget, security guards, and real-outcome updates are unchanged.
- **Retention** (ADR-0127): events older than `retention.events_days` (default
  365) are archived to gzip JSONL under `state/archive/events` and deleted
  under a guarded exception to the append-only trigger. Daydream logs, closed
  budget windows, and resolved alarms prune on their own windows; accepted
  artifacts, corrections, and quarantine rows are kept. Archive keeping is
  user-configurable (forever by default, or by age/size). A daily scheduler
  audits one `retention_run` event.

### Pre-first-use hardening — 2026-11-06

- **Verification harness integrity** ([ADR-0120](docs/adr/0120-verification-harness-integrity.md)):
  code candidates can no longer overwrite tests, conftest, runner manifests, or
  other harness files. Filtered paths are audited and excluded from git-as-undo.
- **One terminal finalization path** ([ADR-0121](docs/adr/0121-one-terminal-finalization-path.md)):
  HITL rejection/expiry, UI cancel, panic, and phase failure now share the
  engine's idempotent finalization (scheduler, outcome, process, budget,
  scratch, pod). The outcome is captured before scratch cleanup, so reflection
  loops are no longer zero.
- **Actual cast and actual arm** ([ADR-0122](docs/adr/0122-actual-cast-and-arm.md)):
  cross-family judgment uses the pool's actual families; migration 0039 records
  the first-cycle candidate arm; retries and task features are populated.
- **Pause and recovery lifecycle:** parked jobs stop their Job Pods, a periodic
  reaper drains paused/awaiting pods, and boot resumes transient power/operator
  pauses only. Manual and context-floor pauses remain explicit.
- **Crash safety:** comparison is idempotent when the final artifact was
  accepted before the job completed, and a missing repository snapshot fails
  the code job instead of testing a tree without the repository.
- **Token accounting:** reasoning tokens are telemetry, not an additive cost;
  completion counts already include hidden reasoning.
- **Process scorecard:** failed/cancelled jobs are scored, judge-only finals are
  not labeled regressions, and a completed previous win is not labeled failed.
- **Field refinement improves instead of no-oping** ([ADR-0105](docs/adr/0105-field-authoring-assist.md)):
  the editor now treats improvement as the default for usable non-empty text,
  makes one forced-improvement pass when the model echoes the draft, carries
  project/form/system context, and returns explicit empty-field guidance.
- **First use:** the Core Pod mounts `~/athanor/repos` at the same absolute path
  ([ADR-0123](docs/adr/0123-host-visible-repository-mount.md)), repository paths
  are validated, plan approval waits for the bounded pre-index, stale Core
  containers are recreated on image/mount changes, and `install.sh` gains
  `--rebuild`.

### Cognitive loop — job notebook and persistent working memory — 2026-11-06

- **Job notebook** ([ADR-0109](docs/adr/0109-job-notebook.md)): migration 0038
  adds a bounded, append-only per-job record of the plan, hypotheses,
  evaluation results, regulator decisions, synthesis, and comparison. It is
  injected in pinned tier 2 (`WORKING NOTES`), capped at 200 entries per job
  and 4 KiB per prompt, and is engine-written rather than model-self-reported.
  The plan, candidate outcomes, and decisions now survive every phase.
- **Learned candidate selection** ([ADR-0110](docs/adr/0110-learned-candidate-selection.md)):
  a data-gated UCB selector reads observed candidate-count arms from strategy
  outcomes and adjusts the first attempt. It is a no-op until an arm has eight
  samples, never overrides the retry ladder, and audits every change.
- **Pairwise judge** ([ADR-0111](docs/adr/0111-pairwise-judge.md)): opt-in
  A/B comparison in both orders. Agreement decides; disagreement is audited as
  `judge_position_bias` and falls back to the pointwise judge.
- **Mid-job clarification** ([ADR-0112](docs/adr/0112-hitl-clarification.md)):
  planning/reflection can emit `QUESTION:`; the job parks as a HITL request,
  the answer is written to the notebook before resume, and the job continues.
- **Read-only observation** ([ADR-0113](docs/adr/0113-read-only-observation-tool.md)):
  a code repair may request one repository-relative file; the engine reads it
  through an envelope-gated `read_file` route, writes it to the notebook, and
  never exposes write/execute/network.
- **Job-summary memory** ([ADR-0114](docs/adr/0114-job-summary-memory.md)):
  a completed job writes a bounded deterministic memo into project memory; the
  existing tier-5 retrieval can find it for the next job.
- **Reframe as replanning** ([ADR-0115](docs/adr/0115-replanning-in-notebook.md)):
  a regulator reframe appends a revised plan to the notebook; later plan
  entries supersede earlier ones.
- **Cognitive-loop diagnostic** (`eval/diagnostic/`,
  [protocol](docs/probes/ceiling-diagnostic.md)): a non-frozen corpus and
  `make diagnostic` target; bench telemetry now reports learned selections,
  replans, observations, clarifications, and memory writes.
- **Benchmark v3 portfolio** ([ADR-0116](docs/adr/0116-benchmark-portfolio.md),
  [plan](docs/frozen-corpus-v3-plan.md)): paired single-shot controls,
  iterative-repair and long-horizon families, checkpoint scoring, injected
  adversity, and process metrics. v2 remains the historical floor and is not
  edited.
- **Sequence tasks** (`tools/bench/sequence.go`): a diagnostic task may
  declare `steps:`; the runner executes them in one project, patches each
  step's check, and records per-step results plus `progress`. The
  `diag-sequence-memory` task and `make diagnostic-pair` are the first
  checkpoint and paired-arm run shapes. After the Markdown contract was made
  explicit, the full arm passed **3/3** on the sequence; the earlier failures
  were unstated `#` headings, not missing content.
- **Quality monotonicity** ([ADR-0117](docs/adr/0117-quality-monotonicity.md)):
  when no candidate passes, synthesis now seeds from the **best-scoring**
  candidate, not the last; a final hard-verifier failure falls back to a
  candidate that passed or scored better. Extra compute may cost more; it must
  not lower quality. The paired report flags any single→full quality
  regression and shows the token multiple.
- **One-shot first** ([ADR-0118](docs/adr/0118-one-shot-first.md)): an opt-in
  policy tries one candidate and escalates to the full count only after it
  fails. The benchmark adds a `cascade` arm and `make diagnostic-cascade`.
  On the sequence it matched full **3/3** at **17.1k tokens** vs **37.8k**
  (2.2× cheaper), with half the calls.
- **Process scorecard** ([ADR-0119](docs/adr/0119-process-scorecard.md)): every
  terminal job writes a deterministic `process_eval` row — one-shot
  sufficient, escalation rescued, wasted compute, or quality regression — so
  the system can learn when the loop was worth its cost.

### Correctness, benchmark parity, and endurance — 2026-11-06

- **Fractional CPU quotas survive the argv** (`internal/jobpod/args_common.go`):
  the job-pod formatter now preserves 0.25-step values, so `1.25` is not
  silently rendered as `1.2`.
- **Markdown URLs keep their underscores** (`internal/ui/markdown.go`):
  emphasis runs before link markup is restored, so `a_b_c` is no longer
  rewritten to `a<em>b</em>c` inside an `href`.
- **The data verifier matches the benchmark contract**
  (`internal/verify/data_checks.go`): `array_length`, `array_unique_by`,
  `array_sorted_by`, and `json_field_matches` are hard engine checks, and
  `checksToExecution` carries them from the corpus. `must_contain_any` is also
  carried and enforced, closing the refusal-task mismatch.
- **Focused document rerun**: the five previously failing document tasks now
  pass **5/5** on the final binary (the refusal task needed the
  `must_contain_any` fix; the other four passed on the current prompt).
  Evidence: [bench-v2-doc-rerun-20261106](docs/probes/bench-v2-doc-rerun-20261106.md).
- **Declared checks are prompt-visible** (`internal/prompt/assemble.go`):
  the exact parser-enforced limits render in pinned tier 2 instead of being
  left implicit in prose criteria.
- **The UI bounds its run history** (`internal/ui/runs.go`): completed
  discovery, plan, index, and pull entries are capped at 64 per map.
- **Request bodies are capped** (`internal/server/body_limit.go`): an 8 MiB
  outer limit protects every external handler.
- **SQLite driver currency**: `github.com/mattn/go-sqlite3` moves from
  v1.14.0 to v1.14.53; FTS5, migrations, backup/restore, and the Core Pod
  smoke were re-run against the new amalgamation.

### Qualification v2 — broader, inspectable, ten-minute prior — 2026-11-06

- The default qualification ladder grows from 22 to **41 cases** (19 grounded
  generators + 22 fixed-label judges), with a **53-case** deep ladder. The new
  cases put pressure on state, ordering, schema shape, concurrency, injection,
  idempotency, timeouts, data integrity, document structure, audience,
  accessibility, secrets, and test isolation.
- The screen is capped at **10 minutes** (deep 20), resumable per case, and
  still records partial results. It is explicitly a prior, not the frozen
  benchmark.
- Every case now stores its question, expected answer, actual answer, pass/fail,
  duration, and error. Qualification and Models render per-model expandable
  evidence.
- The measured pool derives a **small/medium/big baseline** for `wide`, `main`,
  and `tall` from size tiers plus role-specific capability scores. `main` is
  the medium default; a clearly better tier can override by a >0.1 score gap.
- The Models page calls the `N/100` number **host capacity**, not model quality,
  and explains the RAM/CPU/disk heuristic.
- Resource inputs use finer increments (1 MB for reserve, 64 MB memory, 0.25
  CPU, 8 PIDs, 32 MB /tmp) so values can be tuned without step-validation
  errors.
- Design and benchmark analysis: [qualification-v2.md](docs/qualification-v2.md).

### Project priority, refinement reliability, and theme distinction — 2026-11-06

- **Project priority** ([ADR-0108](docs/adr/0108-project-priority.md)):
  critical/high/medium/low on each project, default medium. A partial unique
  index keeps at most one critical project; setting a new critical demotes the
  old one to high in the same transaction. Priority orders the dashboard and
  project list, is editable on the project page, and is exposed through the
  API. It does not preempt an already running job.
- **The refinement wand is reliable again** ([ADR-0105](docs/adr/0105-field-authoring-assist.md)
  amendment): a usable field (four or more words) gets one explicit retry
  before clarification; if the model still refuses, the field is left unchanged
  with a note instead of being replaced by questions. Short placeholders still
  get field-specific questions. The prompt now says a short sentence is valid
  and asks for missing details as assumptions.
- **Themes are genuinely distinct.** Monokai Light is now a cool slate palette
  and Solarized Light uses Solarized's blue/cyan accents, so neither collapses
  into Ember Paper. Theme preview cards already render their own palette, and a
  test now fails if two themes share a background token.

### Accelerators as first-class resources — 2026-11-06

- **Host GPU/NPU probe.** `athanor start` detects CUDA/NVIDIA, ROCm/AMD, and
  Metal/Apple plus NPU presence, and passes the record to the Core. The doctor
  row names the backend, VRAM, device count, and unified memory, and notes an
  NPU as inventory-only.
- **Discrete GPUs budget VRAM.** Resources and Models show the accelerator and
  the full-GPU model budget (VRAM minus display headroom); a larger model is
  reported as partial offload with the spill size. Unified Apple memory keeps
  the host budget and is labeled as unified.
- **One fit limit.** Pool context capacity, auto-assignment, qualification, and
  the model-fit warning all use the effective GPU/host limit.
- **Job Pods stay CPU-only by default.** GPU passthrough remains a future
  opt-in, HITL-gated capability; the default isolation posture is unchanged.
  [ADR-0107](docs/adr/0107-accelerators-as-resources.md).

### Backlog completion — 2026-11-06

- **Every long-running surface has a cancel control.** Discovery, planning,
  model pulls, and qualification are cancelled through the context that
  started them; the durable session is marked failed/cancelled and the page
  returns to a retryable stage. Completed qualification cases are kept.
- **The watch view has a phase timeline** derived from transition and
  `llm_call` events: phase, start, duration, call count, and real token spend,
  with the running phase counting up to now.
- **Code artifacts are highlighted and line-numbered** by a small in-tree
  tokenizer (Python, Go, JavaScript/TypeScript, Rust, Java, Ruby, shell, YAML,
  JSON), with the gutter outside `<pre>` so Copy remains source-only.
- **Confirmations use a styled dialog**, not `window.confirm`; Settings adds
  compact density, and six distinct themes whose preview cards render their own
  palette.
- **Timestamps are human.** Recent work reads “5m ago”, today keeps the clock,
  yesterday is labeled, and older work gets a date. The home surface is called
  Dashboard everywhere.
- **Artifact bytes are searchable** with a bounded recent-content scan and a
  match snippet; search still avoids unbounded disk reads.
- **Per-project execution overrides are editable in the UI** — test/build
  command, linters, fixture path/root, data schema, and declared checks.
- **`athanor job watch` streams audit events**, not only state changes;
  `-events=false` restores the quiet mode.
- **The host-reserve warning is actionable in place.** The Resources step now
  warns when the Podman VM is larger than the host reserve and offers the
  recommended value (VM + 1 GiB); the Models step repeats the plain-language
  explanation with “use recommended and restart” and “open Resources” actions,
  and a fix started on Models returns there after the restart. Continuing is
  explicitly allowed; the warning is about headroom, not a hard failure.
- **The reserve now has an adaptive floor** ([ADR-0106](docs/adr/0106-adaptive-host-reserve-floor.md)):
  `host_reserve_mb: 0` means auto; the effective value is clamped to the
  detected Podman VM size (or 2 GiB without a VM), recommended at VM + 1 GiB,
  and the UI refuses to save below the floor. A value between the floor and the
  recommendation is allowed with a non-blocking warning. Auto-assignment,
  qualification, and the pool fit limit use the same effective value.

### UX, trust, and daily-loop pass — 2026-11-06

- **A handler panic no longer drops the connection.** `internal/server`
  contains a panic to one request, preserves `http.Flusher` for SSE, and
  leaves an already-started stream alone. `TestRecoverMiddleware*`.
- **The error surface is honest.** Missing entities are 404, timeouts are
  distinct, storage errors are replaced with a generic message, and the page
  no longer claims "nothing was changed" for multi-step actions.
- **A failed run explains itself.** The watch page promotes the newest
  `job_failed`/`job_panicked` event with retry, trace, and project links; the
  illegal Pause control is hidden for queued/awaiting jobs. The stream accepts
  `?after=` so events written during a reconnect gap are delivered, token
  output is appended instead of rebuilt, and both the event list and raw output
  are capped.
- **Approvals are decisions, not JSON.** The dashboard renders a human label,
  the payload as fields, project/job links, and an explicit expiry countdown.
- **Artifacts are presented by kind.** Code candidates render as source (not
  Markdown), multi-file trees render per file with copy buttons, datasets and
  configuration render as inert text, media never enters the page, and
  `GET /ui/artifacts/{id}/download` serves the exact verified bytes. Code
  artifacts show the agent branch and commit; diffs are per file.
- **Candidates can be compared.** `GET /ui/compare?a=&b=` diffs any two
  artifacts; the watch page has a compare form.
- **Daily surfaces.** `/ui/jobs` is a filterable run history; `/ui/digest` is a
  windowed morning digest; alarms resolve from the Inbox; strategy insights
  promote/mute in Statistics; a project can file a HITL-gated push request.
- **Repository indexing is backgrounded.** Project create and the project page
  start a bounded index pass with visible status instead of blocking the
  request.
- **Persona routing is editable in Setup** with installed-model validation and
  the same safe config writer used by onboarding.
- **Search is wider.** Tasks and artifacts match a project name, and runs match
  their task/project, not only id/state.
- **The shell shows freeze, active runs, and waiting approvals on every page.**
- **Performance.** The model catalog is cached (the 2s qualification poll no
  longer performs `/api/tags` + N × `/api/show` per render), pooled state is
  written only on change, embedded assets revalidate with an ETag, and project
  pages bound their history.
- **Polish.** Submit guards, palette focus trap/sequencing, mobile card
  scrolling, toast `aria-live`, and a link-escaping fix (`&` is escaped once).

### Model capacity, context, and qualification — 2026-11-06

- **The host reserve is operator-set.** `inference.host_reserve_mb` defaults to
  4096 MB and covers the OS, apps, the Core, and the Podman VM. The Resources
  step exposes it, and the model-fit budget is `host RAM − reserve`. The pool
  step shows the resulting fit limit and the Podman VM size, with a warning
  when the reserve is smaller than the VM.
- **Context has a capacity and a working window.** Capacity is computed per
  model from its weights, native context, and KV bytes/token (from Ollama
  metadata or a qualification measurement): `max_ctx = (fit budget − weights −
  1.5 GiB safety) / kv_per_token`, capped by the native window. The working
  window keeps the wide/tall split (65,536 down to 8,192) and is capped by
  capacity. A model is excluded only when even 8,192 tokens do not fit. Models
  with unknown KV metadata (notably MLX) get a measured fallback from
  qualification.
- **Qualification is broader and per-capability.** The default ladder now has
  10 deterministic generators and 12 grounded judge pairs covering general,
  code, data, document, text, and media work. Judge results strengthen both
  overall judgment and the capability they exercise. The deep ladder adds
  long-context, repair, citation, injection, integrity, test-quality,
  accessibility, and tone cases. The wall bound is two hours and the run stays
  resumable.
- **The audit uses the same reserve.** `athanor models -audit` defaults to the
  4 GiB reserve (or the config value) so startup fit checks and the pool agree.

### Generalized project language — 2026-11-06

- **Discovery describes a direction, not a business.** The prompt, JSON keys,
  UI, and database now use `domain`, `focus`, `audience`, `need`, `approach`,
  `format`, `availability`, `first_deliverable`, `first_check`,
  `time_to_first_deliverable_days`, `setup_cost_usd`, and `alternatives`.
  Migration 0036 renames the legacy columns in place.
- **Portfolios stay inside the goal.** The old prompt and validator forced at
  least four unrelated industries, which is how a news project produced
  generic business pitches. The contract now varies approach, audience, scope,
  format, and first deliverable within the goal, and requires at least three
  distinct approaches.
- **Plans are first iterations, not 30-day business sprints.** Both the AI
  plan prompt and the deterministic fallback use a gather → produce → check →
  decide sequence, with code projects inspecting the repository first and data
  projects normalizing inputs.
- **Every capability has a rubric.** Data checks schema, provenance, and
  determinism; media checks format, clarity, and accessibility; the code rubric
  is language-neutral instead of Python/docstring/ruff-specific.
- **Examples and docs are neutral.** The first-run brief, new-project help,
  README, and test fixtures use news, code, data, policy, and media examples.

### First real-use run — 2026-11-05

- **Prose deliverables stay prose.** Capability inference now matches whole
  words and singular/plural nouns, weights concrete implementation verbs above
  ambiguous ones like "compile" or "build", and drops capabilities that carry
  no real weight. A daily-news goal is `document`, not `code`. Proof:
  `TestInferCapabilities`, `TestInferTaskCapability`.
- **Hard-task panels are capability-aware.** Code keeps up to ten independent
  implementations; document, text, data, and media tasks stop at five. A
  divergence pass also draws from at most three distinct resident models, so a
  single local GPU does not spend the session swapping weights. Proof:
  `TestCapCandidatesForCapability`, `TestAdaptivePolicy_HardHintRaisesToHardCeiling`.
- **Work starts only after plan approval.** The "Create and start now" path is
  gone; creating a project always lands in onboarding, and the approved plan is
  what creates and starts the task graph.
- **Fallback plans follow the direction.** The deterministic plan no longer
  says "customer", "pain", "pricing", "validate demand", or "25 prospects". It
  describes domain, audience, need, approach, format, first deliverable, and a
  gather → produce → check → decide sequence with inferred capabilities.
- **The pre-plan placeholder task is retired.** Approving a plan removes the
  metadata-only task created with the project when nothing has run, so the
  project page shows one coherent graph.
- **Discovery and planning wording is non-commercial by default.** The
  portfolio header and the plan prompt no longer assume a market or a paid
  offer.
- **Ollama residency is visible.** `athanor doctor` warns when more than one
  model is resident and prints the single-slot environment settings.
- **First-run model warnings point at the next step.** Before any persona is
  assigned, the Environment check no longer prints a five-model, tens-of-GB
  pull list; it points at the Models step, where installed models are chosen.

### Containment and durability hardening — 2026-11-05

- **Job Pod execution is bounded and race-free.** `Exec` reads pod state under
  the manager lock; `podman exec` output is capped at 256 KiB per stream so a
  chatty test cannot OOM the Core; stale token directories are swept at boot.
  Proofs: `TestStart_KeepsTokenInMemoryByDefault`, `TestCappedStream*`,
  `make test-integration`.
- **Accepted trees cannot write through repository symlinks.** Git-as-undo
  canonicalizes the parent, rejects a symlinked destination, and replaces a
  sibling temp file atomically. Proof: `TestGitClientCommitTreeRefusesTrackedSymlink`.
- **Artifact bytes are durable before the row commits.** Content is written
  through a temp file + fsync + rename, so a power loss cannot leave a committed
  artifact with missing bytes. Proof: `TestWriteContentAtomicReplacesSymlinkWithoutFollowing`.
- **The job token no longer enters untrusted pod code by default.** The Core
  keeps it in memory for its own internal-API calls; `/run/athanor` is opt-in
  (`Spec.MountToken`). The read-only mount remains available for a future
  pod→Core direction.
- **Inbox and egress survive restarts.** Startup rescans existing inbox files,
  watches subdirectories, and the egress cursor is persisted in `system_state`.
- **Persisted state failures are loud.** Composition pool, operator mode, and
  onboarding/qualification reads distinguish `ErrNoRows`; an operator `Set` that
  cannot persist restores the old in-memory mode and returns the error.
- **Migration files are checksummed.** Editing an applied migration is now a
  loud forward-only violation.
- **Event reads are bounded.** `GET /jobs/{id}/events` takes `limit` plus
  `after_id`/`before_id`; the watch page uses a 100-row newest-first read; page
  templates are parsed once and cached.
- **CLI and config honesty.** CLI requests have a 10-minute client timeout;
  multi-document YAML configs are rejected; the API always infers capabilities
  instead of honoring a legacy archetype; CLI help matches the 3–500 goal floor.
- **Core Pod and packaging.** Core launch adds `no-new-privileges` and a pids
  cap; the scratch host directory is `0700`; the optional
  `jobpod-polyglot-image` target documents and provides non-Python toolchains.
- **CI.** The test job verifies both frozen corpus digests; coverage floors now
  include the ingress/egress/scanner, internal runner, jobpod, composition,
  assist, operator, onboard, and finetune packages.
- **Docs.** Personas are documented as presets under ADR-0104, the tmpfs/token
  descriptions match the code, and the first-use table is marked historical.
- **Budget.** Reasoning tokens count toward live spend and outcome cost.

### Field authoring assist — 2026-11-05

- **Every major prompt field gets a wand.** A small button beside project and
  task goals, acceptance criteria, discovery brief fields, interview answers,
  correction reason/desired behavior, job/interruption notes, and review notes
  refines the current text for that field's actual downstream purpose. The
  original is kept; **Revert** restores it. Nothing is applied silently, and the
  page still works without JavaScript. [ADR-0105](docs/adr/0105-field-authoring-assist.md).
- **One contract per field, not a generic rewrite.** `internal/assist` owns the
  purpose, requirements, preservation rules, and length target for each field.
  The model returns `{text, notes, added_assumptions}`; invented facts,
  requirements, URLs, names, and numbers are forbidden. Sources are excluded
  from the wand for now.
- **The editor can say “✓ Idealized.”** If the current text is already correct,
  complete, and ideal for the field, the model must return it unchanged and the
  UI shows a check-mark pop-up instead of replacing it. The user can keep
  editing and wand again, so the field is negotiated rather than one-shot.
- **The editor can ask instead of guessing.** A blank, nonsensical, or
  underspecified field produces one to three specific clarification questions
  under the field. The user answers in place, then refines again. Explicit
  sources are clarified but never altered or invented.
- **Local, bounded, and measured.** The assist uses one tool-free model call
  through the measured pool (quality preferred) with a JSON response, a hard
  input/output bound, and a visible error on failure. Proofs:
  `TestRefineParsesStructuredProposal`, `TestRefineAcceptsPlainTextFallback`,
  `TestRefineRejectsUnknownFieldAndEmptyText`, `TestProofreadModeHasStrictContract`,
  `TestAssistHandler`.

### Model readiness without forced personas; a longer qualification — 2026-11-05

- **Missing legacy persona models are a warning, not a failure.** The doctor and
  the environment step no longer fail a fresh install because the built-in
  default personas are absent; the measured pool is authoritative. The
  remediation is still shown, but it does not block setup.
- **A size-aware, optional core set appears before qualification.** The Models
  step suggests at most four modern models for this machine's RAM and lets the
  operator pull them explicitly. Nothing is required, and every model remains
  removable.
- **Qualification is longer and broader.** Smoke is now 14 grounded cases per
  model (6 generation, 8 judgment); deep is 24 (12 generation, 12 judgment),
  adding data counting/filtering, document extraction/citation, API behavior,
  boundary handling, secret hygiene, test quality, and citation honesty.
  Proofs: `TestDefaultLadderIsWellFormed`, `TestDeepLadderExtendsSmoke`,
  `TestRunMissingModel` (warn).

### Self-applying resources, model management, and deeper selection — 2026-11-05

- **Resources are adjustable and the Core restarts itself.** The first-use
  Resources step now exposes the Job Pod memory ceiling, CPUs, `/tmp`, and PID
  limit as real inputs. Applying them writes and validates `config.yaml`,
  exits the daemon with the supervisor code (75), and the Core image's
  entrypoint loop relaunches it in place. The browser shows a restart page and
  reloads when the Core returns; the operator never restarts a container.
  Proof: `TestWelcomeAppliesResourceLimitsAndRestarts`,
  `TestWelcomeRejectsImpossibleResourceLimits`; the `athanor-entrypoint`
  supervisor in the Core image.
- **Model management after setup.** `/ui/models` is a first-class surface:
  pool membership, add/remove, the machine score, measured ranking, and smoke
  or deep qualification. It is linked from the Insights navigation. Proof:
  `TestModelsPageManagesPoolAfterOnboarding`.
- **The machine is a visible score.** Host RAM, CPU, and free disk produce a
  0–100 machine profile; it is shown on the pool page and stored with the
  pool, so ranking is explicitly “on this computer.”
- **Qualification has a deep tier.** `onboard.DeepLadder` adds long-context
  retrieval, schema output, code repair, injection resistance, and data
  integrity cases. Deep runs are opt-in and resumable. Proof:
  `TestDeepLadderExtendsSmoke`.
- **Budgeted exploration and learned panel selection.** Low-risk text and
  document jobs occasionally draw the runner-up (deterministically, logged as
  `cast_exploration`), and a measured panel advantage can upgrade a
  single-candidate plan (`template_panel`). The panel/solo evidence is stored
  and needs four outcomes before switching. Proofs:
  `TestPreferPanelNeedsEvidence`, `TestMachineScoreIsBoundedAndVisible`.
- **Accepted work exports as a fine-tuning dataset.** `athanor finetune`
  writes JSONL examples from accepted, non-proposal artifacts with their task,
  acceptance criteria, and provenance. It does not train; a trained model is
  adopted as a new pool entry and must qualify like any other. Proof:
  `TestExportAcceptedWorkAsJSONL`.

### Model pool and composition casting — 2026-11-05

- **The measured model pool is live.** `internal/composition` persists a
  machine-local pool with per-capability and per-stance success counts, blends
  project-scoped evidence with the global prior, and selects deterministically
  (score, context, name). The engine consults it at every phase, draws
  divergence candidates from multiple models when available, prefers an
  independent family for judgment, and feeds terminal outcomes back into the
  pool. [ADR-0104](docs/adr/0104-composition-space-not-personas.md).
  Proofs: `internal/composition` pool/ranking/scope/round-trip tests,
  `TestSelectorResolvesPhaseAndSyntheticRole`,
  `TestSelectorCastsDivergenceAcrossModels`.
- **First use is pool-first.** The Models step lists the installed catalog with
  add/remove membership, recommends pulls when fewer than four models are in
  the pool, and explains the degraded mode. The Qualification step measures
  every pool model and shows a per-capability ranking with sample counts; the
  only user override is removing a model. Proofs:
  `TestWelcomeModelsSelfSelectAndApply` (pool membership),
  `TestWelcomeQualificationStartsInline`.
- **The five fixed roles are now presets and a compatibility fallback.** The
  legacy persona ladder remains on `/ui/setup`; no new selection depends on it.

### Model composition design — 2026-11-05

- **Fixed personas are superseded by a model composition space.** An attempt is
  a model × stance × context view × focus × params × tools tuple; a
  deliberation is a graph of attempts plus aggregation, deterministic
  verification, and a budget. The user owns pool membership; Athanor owns the
  ranked roster and casting, seeded by an Athanor-shaped qualification suite
  and updated by grounded outcomes per user, computer, project, and job. The
  five role names survive as presets only. Behavior is unchanged until the
  shadow-mode policy lands. [ADR-0104](docs/adr/0104-composition-space-not-personas.md).

### Household modes and operator control — 2026-11-05

- **Athanor now has an explicit household mode.** Deep is unattended work with
  no feedback expected, Full allows work and daydreaming when nothing better is
  queued, Lite is user-started work only with one job and a halved Job Pod CPU
  ceiling, and Stopped refuses new work, pauses active jobs (resumable), stops
  pods, and unloads configured models until an explicit Resume. The dashboard
  exposes all four, a red Stop, Resume, 30m/1h "use the computer" holds, Auto,
  and the active reason/allowances. [ADR-0103](docs/adr/0103-household-operating-modes.md).
  Proofs: `internal/operator` mode/hold/persistence/ceiling tests,
  `TestOperatorGateHoldsQueuedWork`, `TestOperatorPauseAllAndResumeAll`,
  `TestDashboardShowsHouseholdMode`, `TestModeControls`.
- **Auto never claims the user is away without evidence.** Presence comes from
  an optional host heartbeat (`ATHANOR_PRESENCE_FILE`); a missing or unreadable
  file means "present", so Auto defaults to Full rather than Deep.
- **Daydreaming is Full-only**, and the engine consults the operator gate at
  every phase boundary, including Enqueue, so Stopped work stays queued instead
  of reserving a slot or an admission grant.

### Acceptance, feedback, language, and containment hardening — 2026-11-05

- **The memory budget now describes two real budgets, not a made-up sum.**
  The host inference budget uses the largest *configured persona* model, host
  RAM, the OS/apps reserve, and the Podman VM allocation; installed-but-unused
  models do not count. The Job Pod ceiling is shown separately against runtime
  memory. Combined host pressure is flagged even when the model alone fits the
  audit. [ADR-0102](docs/adr/0102-separate-host-and-runtime-memory-budgets.md).
  Proof: `TestBudgetForSeparatesHostInferenceAndRuntimeSandbox`.

- **Discovery is transparent while it runs.** The project onboarding page
  shows the request summary, model, prompt size, received bytes, current stage,
  a coarse percent, elapsed time, a stage log, and a bounded tail of the raw
  model output, refreshing every 2 seconds. It no longer shows a static 35%
  bar. Proofs: `TestProjectOnboardingShowsDiscoveryTransparency`,
  `TestDiscoveryProgressMapping`, `TestGenerateReportsDurableProgress`.
- **Discovery handles real local-model output.** The single call now uses a
  larger bounded output budget (12,288 tokens), a JSON-array response schema,
  thinking disabled, and a tolerant parser that accepts a truncated array or
  concatenated option objects. A failed run shows the raw tail in the error
  notice. Proofs: `TestParseSalvagesTruncatedArray`,
  `TestParseAcceptsConcatenatedObjects`.
- **Approved plans actually use their declared sources.** The validation task
  receives the `fetch_url` tool when the brief names allowlisted sources, and
  the UI wording now says sources are recorded in the plan and fetched by
  research tasks rather than implying discovery fetches them. Proof:
  `TestCreateDAG` invalid-tool coverage and the project onboarding flow.

- **Qualification now runs inside the setup wizard.** The Qualification step
  starts the bounded run in place, shows a percent progress bar, elapsed time,
  and an estimated remaining time, and auto-refreshes every 2 seconds. It no
  longer sends the operator to the separate Setup page; the run is resumable
  and Continue can be pressed while it runs. Proofs:
  `TestWelcomeQualificationShowsInlineProgress`,
  `TestWelcomeQualificationStartsInline`, `TestQualificationViewPercentAndEstimate`.

- **Cost-aware ties cannot overturn a hard verifier failure.** The F4-T6
  tie-break now uses the final artifact's record, requires a known previous
  score, and is skipped when a decisive hard verifier failed; the reward-hacking
  guard still runs first. [ADR-0100](docs/adr/0100-acceptance-and-feedback-evidence.md).
  Proof: `TestCostAwareEligibleRefusesHardVerifierFailure`.
- **Single-family installs can accept follow-up code.** A verifier pass at or
  above the previous accepted score is decisive, and with no cross-family judge
  the deterministic pass is accepted with an audited mismatch instead of
  rejecting every later task under a completed job. Proof:
  `TestVerifierFirst_SameFamilyPreviousArtifactAccepted`.
- **Candidate work trees are isolated.** `RunCode` resets `/tmp/work` and
  re-materializes the repository snapshot per candidate; `RunTests`/`Lint` do
  not reset; a refused `execute_code` never falls through to a pristine-tree
  test. Proofs: `TestPodExecutor_RunCode_ResetsWorkDirPerCandidate`,
  `TestCodeJob_NoTestRunWhenExecuteCodeDisallowed`.
- **Rejections produce CorrectionRecords.** Test, evaluator, security,
  comparison, loop, and budget rejections now capture through
  `internal/engine/feedback.go`; `hallucinated_path` remains a documented
  detector gap.
- **Budget wall time and live spend.** Settlement records elapsed wall time and
  each LLM call records incremental token/wall spend; panic and cancel paths
  settle and clean up. Proof: `TestHorizonSettlementRecordsWallTime`.
- **Language-aware generation.** The planner may emit `LANGUAGE:`; repository
  and test-command detection are the fallback. Non-Python candidates are staged
  as trees and prompted in their language; Python keeps the direct shorthand.
  [ADR-0101](docs/adr/0101-language-aware-generation-and-fixtures.md). Proofs:
  `TestParseLanguageHint`, `TestDetectLanguageFromCommand`,
  `TestCodeInstructionNamesLanguage`.
- **Fixtures are contained.** `fixture_path` must live under `fixture_root` or
  the repository; a fixture with no boundary is refused; the benchmark sets
  `fixture_root`. Proof: `TestReadFixtureTreeRejectsEscapeFromAllowedRoot`.
- **Prompt accounting** gets a rune-count floor for multibyte text;
  `max_concurrent_jobs > 1` warns about SQLite serialization; CI gains a macOS
  vet + race job.

### Measured model fit and startup guard — 2026-11-04

- `athanor models -audit` loads each configured persona model at its context
  target, reads Ollama’s actual resident size from `/api/ps` (weights + KV),
  unloads it, and writes `model-fit.json`. `athanor start` enforces that plan:
  a stale audit, a changed persona model/context, or a measured non-fit is a
  hard error; a missing audit is a warning.
  [ADR-0099](docs/adr/0099-measured-model-fit.md). Proofs:
  `TestRunModelAuditMeasuresLoadedSize`, `TestCheckModelAuditFailsOnMeasuredNonFit`,
  `TestCheckModelAuditRejectsStaleConfig`.
- The audit plan is shown on the Setup page with file size, measured loaded
  size, context, and fit. Proof: `TestSetupPageShowsMeasuredModelAudit`.
- Persona auto-selection no longer considers embedding models: `wide` is the
  smallest **chat** model, never `nomic-embed-text` or another embedding-only
  model. Proof: `TestEmbeddingModelsAreNotPersonaCandidates`.

### Adaptive Job Pod limits — 2026-11-04

- The Resources step no longer exposes CPU, `/tmp`, or PID fields. `job_pod`
  limits are now a ceiling; each job is sized from its task capability (code /
  media 100%, data 75%, document 50%, text 40%) with safe floors, and the
  onboarding action derives the internal values. The step now distinguishes
  **runtime RAM** (the Podman VM, which bounds Job Pods) from **host RAM** (used
  by Ollama and macOS) and states that macOS cannot reserve host memory.
  [ADR-0098](docs/adr/0098-adaptive-job-pod-limits.md). Proofs:
  `TestAdaptiveLimitsScaleByCapability`, `TestRecommendedResourcesIsAdaptive`,
  `TestPodLifecycleAdaptsLimitsToTaskCapability`.

### Onboarding readiness order — 2026-11-04

- The first-run wizard now runs the environment/doctor checks **last**, as a
  final readiness summary after resources, models, qualification, and
  preferences, instead of making them the second step. Proof:
  `TestOnboardingEnvironmentCheckIsFinal`; the advance test now moves from
  Welcome to Resources.

### AI plans, capacity-aware concurrency, and GPU visibility — 2026-11-04

- **AI-authored plan candidates.** After choosing a discovery direction, the
  onboarding flow can generate three distinct 30-day plans (fastest validation,
  deepest quality, lowest cost), validate and score them deterministically, and
  let the operator select one before approval creates tasks. Sessions are
  durable and option-scoped, so a plan generated for one direction cannot be
  approved after the operator chooses another; the deterministic plan remains
  the fallback. Migration 0035 adds `plan_sessions` and `plan_candidates`.
  [ADR-0097](docs/adr/0097-ai-plan-candidates.md). Proofs:
  `internal/planning` tests; `TestProjectOnboardingAIPlanFlow`,
  `TestProjectOnboardingIgnoresStalePlanAfterDirectionChange`.
- **Capacity-aware concurrency.** `limits.max_concurrent_jobs` is now a real
  operator ceiling applied by `power.Ceiling`: the shipped default stays 1, the
  autonomous profile may use the configured value, and the interactive profile
  throttles back to one job. Inference serialization is unchanged.
  [ADR-0096](docs/adr/0096-capacity-aware-concurrency.md). Proof:
  `TestCeilingRespectsInteractiveAndOperatorMax`.
- **GPU visibility and a Linux/GPU guide.** `doctor` reports an NVIDIA GPU and
  its VRAM through `nvidia-smi` when the host probe can see it, says explicitly
  when it is running inside the Core Pod, and the new
  [Linux/GPU guide](docs/linux-gpu.md) covers the CachyOS / 32 GiB / 1080 Ti
  class. Proofs: `TestRunReportsGPU`, `TestRunReportsGPUNotVisibleFromCore`,
  `TestRunReportsNoGPU`.

### GUI, onboarding, and discovery — 2026-11-04

- **First-class GUI foundation.** The local UI now has a persistent rail
  (Home, Inbox, Projects, Library, Insights, System), a Monokai base theme with
  Ember Paper and four alternatives in Settings, embedded CSS/JS, a strict CSP,
  a safe Markdown reader for artifacts and plans, global search + sitemap +
  command palette, HTMX-enhanced search, a project-centered Home with a 24-hour
  digest, project tabs, and a Watch view with a phase stepper and candidate
  cards. [ADR-0095](docs/adr/0095-first-class-gui-and-onboarding.md).
- **Machine onboarding.** `/ui/welcome` is a once-per-computer wizard:
  environment checks, explicit persona-model pulls, the optional bounded
  qualification, preferences, and a handoff to the first project. The installer
  prints and opens the URL (`--no-open` for headless hosts). **Updated
  2026-11-04:** the environment step runs `internal/doctor` through the GUI
  (no CLI command required), a new resources step detects RAM/CPU/disk and
  prefills editable Job Pod memory/CPU/tmpfs/PID limits, and the Models step
  explains the roles, lists installed models, and **self-selects a model per
  persona** with an apply-to-config action (atomic write, backup, restart
  notice). Follow-up hardening: the restart flag persists across pages, the
  Core Pod config is mounted read-write so the write lands on the host, an
  in-flight discovery session is durable (a restart shows interrupted/retry
  instead of silently returning to the brief), the Models step shows a RAM
  budget and flags overcommit, and Watch shows evaluation records.
- **Project work is more operable.** Blocked tasks get a **Reset blocked task**
  action (scheduler recovery, with confirmation); task cards show their
  dependency edges; accepted artifacts can be **exported through the egress
  airlock** from the reader; and the Watch view shows evaluation records with
  score, pass/fail, missing criteria, and failed tests.
- **Project onboarding + discovery.** A project now continues into a resumable
  brief (goal, limits, sources, success), a **portfolio** of scored directions
  across industries and niches, a human selection, and a deterministic 30-day
  plan that creates a dependency-ordered task graph. The legacy interview
  remains. Discovery is a separate portfolio stage, not the single-winner
  dialectical loop. [ADR-0094](docs/adr/0094-project-discovery-portfolio.md).
- **Goal floor relaxed.** Goals may be 3 characters; the onboarding brief
  supplies depth. Migration 0034 rebuilds `goals` and adds `project_briefs`,
  `discovery_sessions`, and `discovery_options`.
- **Engine control-plane fixes.** Queued cancellation now commits `cancelled`
  (and no longer underflows the concurrency counter), and an external pause
  during a phase is honored instead of failing the job.

### Fixes — 2026-11-02

- **Background LLM calls are bounded by `inference.max_output_tokens`.** MCE
  compaction (the security persona) and DAG decomposition called the model with
  no `num_predict` cap, so a looping generation ran until the 10-minute HTTP
  timeout and kept generating after the client gave up — sustained CPU with no
  visible job. Both now pass the configured cap. Proofs:
  `TestMCECompactorUsesSecurityAtZeroTemperature` (asserts `num_predict`) and
  `TestDecomposeTallSuccess` (asserts `max_tokens`).

### Project capabilities — 2026-11-02

- **Projects no longer ask for an archetype or a test command.** A project is a
  goal, a repository, and criteria. The system infers a capability set
  (`code`, `data`, `document`, `text`, `media`) from the goal and repository,
  and each task gets one primary capability (migration 0033:
  `projects.capabilities_json`, `tasks.capability`). Mixed projects are
  supported: a code project can contain a document or data task without a new
  project. [ADR-0093](docs/adr/0093-project-capabilities-not-archetypes.md).
- **The test command is repository-owned.** It is detected from `go.mod`,
  `pyproject.toml`/`pytest.ini`, `package.json`, `Cargo.toml`, `Makefile`,
  `pom.xml`, `build.gradle`, or `composer.json`; an explicit execution override
  remains for the benchmark and advanced use. A code task with no detected
  command records `tests_skipped` and falls through to the judge instead of
  inventing `pytest -q`. Proofs: `TestDetectTestCommand`,
  `TestCreateInferredPersistsCapabilities`.
- **The UI/API/CLI default path no longer exposes the taxonomy.** The
  new-project form asks for name, goal, repository, and criteria; the project
  page shows inferred capabilities and resolved verification read-only. The
  legacy `archetype` column and API field remain as a deprecation shim.
  Proofs: `TestFirstUseCopy`, `TestCreateProjectFromUI`.
- **The engine selects rubric, final artifact kind, tool defaults, working
  set, and verifiers from the task capability.** Legacy rows fall back to the
  project's primary capability; the old `Create` wrapper keeps the historical
  `pytest -q` compatibility default for pre-0093 callers/tests, while
  `CreateInferred` is the product path. Proof: `capabilityFor` and the full
  engine suite.

### Benchmark — 2026-11-02

- **Post-P0 full v2 slice: 32/41 (78%).** H 23/26 (88%), X 9/15 (60%),
  code 16/18 (89%; **X-code 4/6**), data 3/5 (60%; up from 0/5), document
  8/13 (62%; down from 13/13), text 5/5. The aggregate is +2 over the pre-P0
  baseline, but the shape is a trade: code/X/data improved and five document
  tasks regressed on `max_words`. All 18 code rows carry the recorded
  `tests_ran` label: 16 test passes, 16 engine accepts, **0 mismatches**, all
  accepted without the judge. 50 m 43 s, 623,677 tokens. One pass, n=41;
  directional, not statistical. [Findings](docs/probes/bench-v2-p0-findings.md);
  raw evidence in `docs/probes/runs/bench-v2-p0-20261102/`.

### GUI — 2026-11-02

- **First-use GUI polish from a real-state review.** Repository paths wrap
  instead of overlapping the metadata columns; the kill-switch card reads
  `Not frozen`/`Frozen`; counts singularize; the nav has a review badge and
  says `Notifications`; the host-dev process shows a supported-runtime banner;
  finished jobs show a live-output empty state instead of a blank box; accepted
  outcomes read as human labels; the project page links `Submit a goal`; the
  new-project form uses a goal textarea and marks code-only fields; the setup
  qualification is marked optional. Proofs: `TestFirstUseCopy`,
  `TestHostDevBanner`, `TestLongRepositoryPathWraps`, `TestPlural`,
  `TestResultLabel`.

### Security — 2026-11-02

- **`golang.org/x/net` bumped to v0.62.0.** `govulncheck` flagged
  GO-2026-6866 (ancestor namespace transitions when rendering raw HTML) and
  GO-2026-6860 (quadratic text-node coalescing) in v0.55.0, both reached via
  Reader Mode (`internal/gateway/reader.go`). The bump also moves the indirect
  `golang.org/x/sys`/`x/text` pins; no API change. `make vuln` is clean.

### Benchmark integrity — 2026-10-29

- **Code rows are labeled by the recorded frozen test, not engine acceptance.**
  The probe reads the engine's per-candidate `tests_ran` events; `code_test_passed`
  is true when any candidate's frozen test passed, and `engine_accepted` is
  reported separately. The report shows test pass vs engine accept and surfaces
  a test-passing candidate the engine rejected. A post-ADR-0092 code row with
  no recorded test is `code_test_missing`, not a silent engine accept; legacy
  rows without the event keep the historical engine-accept label, visibly. A
  DAG run aggregates `tests_ran` across every leaf job.
  [ADR-0092](docs/adr/0092-benchmark-label-integrity.md);
  proofs: `TestCodeTestOutcomeIsTheLabel`, `TestLoadCodeTestOutcome`,
  `TestReportSurfacesCodeTestMismatch`.
- **Non-code checks always score the best candidate.** The v2 "highest-scoring
  proposal" rule now applies even when the engine accepted a weaker artifact;
  the accepted artifact is kept for judge packets. The scored artifact is
  recorded as `scored_artifact_id`. Proof: `TestBestCandidateArtifact`.
- **Onboarding measurements use the benchmark label.** `measure`'s generator
  accept rate now uses `jobPassed` (recorded code test / non-code checks / legacy
  engine accept) instead of `winner new|previous`, so qualification cannot count
  an engine accept the frozen test rejected (ADR-0092). Proof:
  `TestGeneratorMeasurementsUseBenchmarkLabel`.
- **Corpus fixture and schema paths resolve version-locally.** The two v2 data
  tasks that declared their `json_schema` under v1 now read the pinned v2
  copy; the frozen YAML and digest are unchanged. Proofs:
  `TestCorpusSchemaPathsResolveWithinVersion`, `TestVersionLocalPath`.
- **The benchmark status is reconciled.** The 2026-10-25 full v2 run is labeled
  a pre-P0 baseline whose code rows are engine accepts; the 2026-10-29 focused
  X-code diagnostic (4/6 host, 3/6 Core) is recorded alongside it. README,
  `eval/bench/v2/README.md`, `frozen-corpus-v2.md`, `bench-v2-findings.md`,
  `bench-xcode-p0.md`, `docs/claims.md`, and the run ledger now agree.
- **The conformance SSE scenario follows the inspector route move.** It opens
  `/ui/events/stream`, not `/ui/events` (the inspector's HTML page); the fake
  daemon exposes both, so a regression fails instead of passing against a stale
  fake. Proof: `TestScenarioUIPagesAndSSE`. The focused live smoke (one X-code
  task) then reported 5/5 conformance and populated the code label (3 tests
  ran, 2 passed; engine accepted): [run](docs/probes/runs/label-smoke-20261030/report.md).

### GUI — 2026-10-29

- **The 0.0.0 GUI is a usable first-use surface.** A shared design system
  (cards, status pills, responsive layout, focus states, skip link), an
  `aria-current` nav, a dashboard that leads with what needs the operator
  (approvals, review queue, active work, recently accepted artifacts, and a
  last-24-hours digest with failure reasons), a blinded review queue, project
  work history (tasks → jobs), the artifact
  presentation surface (what was built / how to run / what it cost / known
  issues), a watch view with persisted event history and pretty live events,
  and rendered error pages instead of plain text. Proofs:
  `TestReviewQueuePage`, `TestArtifactView`, `TestPagesRender`.
- **Setup and notifications close the first-use loop.** `/ui/setup` lists the
  installed Ollama models and persona mapping, runs a bounded, resumable
  qualification (four judge pairs for `security`, three deterministic generator
  cases for `main`, configured + largest alternative), and renders the advisory
  routing proposal as a copyable config snippet. It never writes config.
  `/ui/notifications` plus a header badge shows pending approvals, the review
  queue, active alarms, and failed jobs; the dashboard SSE raises a local browser
  notification for approvals, failures, alarms, and deferrals when permission is
  granted. Proofs: `TestSetupPageRenders`,
  `TestQualificationRunsAgainstFakeOllama`, `TestNotificationsPageAndCount`.
- **Runtime identity is visible.** The page header shows whether the serving
  process is the **Core Pod** or the unsupported host dev path, plus the
  version; the Runtime inspector states the supported runtime. User-facing text
  says "Core", not "daemon". The 0.0.0 plan now defines the browser happy path
  as a gate, not a soft goal. [0.0.0 plan](docs/0.0.0-plan.md).
- **A read-only inspector over the Core's internals.** `Inspect` exposes the
  full event log with newest-first pagination and category/level/job/project/
  text filters; a job trace with task analysis, model calls, tool actions,
  evaluations, artifacts, context/memory events, strategy, and timeline;
  every artifact; compacted memory, chunks, the Dormant Index, embeddings,
  indexed sources, and active chunks; daydream logs; strategy outcomes; and
  runtime personas, budget, alarms, HITL history, and system state.
  Token counts are always shown; exact prompt/response text is opt-in via
  `logging.capture_llm_payloads`. [Inspector](docs/ui-inspector.md); proofs:
  `TestInspectorPagesRender`, `TestQueryEventsDescBeforeLevelQuery`,
  `TestCaptureLLMPayloads`.

### Qualification ladder — 2026-10-29

- **`athanor models -ladder`.** A bounded, resumable, grounded screen over the
  installed models that fit: four deterministic generator cases and six
  fixed-label judge pairs, scored locally (no judge model). Each case is saved
  to `<config dir>/qualification.json`, so an interrupted run resumes; the
  resulting `measurements.json` feeds the existing `onboard.Route` proposal.
  It is a machine-local screen, not the frozen corpus. [ADR-0049](docs/adr/0049-model-onboarding-qualification.md);
  proofs: `TestScoreGen`, `TestLadderStateResumesAndAggregates`,
  `TestLadderChatReadsContent`.

### Arm-tagged outcomes — 2026-10-29

- **Falsifier execution is narrowed to the declared verifier.** A
  model-proposed command would be an unallowlisted command surface inside the
  Job Pod; for `code` the probe is the task's operator-declared verification
  command, already run by the deterministic verifier. A per-unit command
  contract needs an allowlist and a Gate G1 review. ADR-0090 S3.
- **The loop's reasoning spend is now in the outcome record.** Migration 0032
  adds the dominant think arm, estimated reasoning tokens, deliberate-unit
  count, and regulator refine/reframe moves to `strategy_outcomes`, derived
  from the job's `llm_call`, `task_analysis`, and `regulator_decision` events.
  This is the evidence a later selection layer needs to compare arms without
  re-reading the log. Proofs: `TestArmStats`, `TestThinkArmNames`.

### Regulator — 2026-10-29

- **The evaluation checkpoint now classifies the failure instead of only
  describing it.** `internal/regulator` decides settle/refine/reframe/probe/
  defer/abandon from the analysis units, the failure text and signature, and
  the refine counts. The engine attributes verifier output to a unit, allows one
  refine per unit, reframes on a repeated signature, and defers (pauses) rather
  than failing when the horizon grant is spent. A deterministic directive leads
  both the reflection instructions and the next divergence seed. Proofs:
  `TestDecideRefinesAnUnrefinedUnit`, `TestDecideRepeatedSignatureReframesAfterRefine`,
  `TestRegulatorStateRoundTrip`.

### Task analysis — 2026-10-29

- **Planning now emits a structured decomposition.** A fenced `analysis` block
  is parsed leniently into units with a **default `direct`** mode and a
  falsifier; the result is persisted in `system_state` and audited as
  `task_analysis`. A malformed or absent block degrades to one direct unit, so
  the planner stays a proposer (M9-T2b). Not yet consumed by the regulator
  (ADR-0090 S2). Proofs: `TestParseFailsSafe`, `TestAnalysisStateRoundTrip`.

### Thinking wire — 2026-10-29

- **A bool cannot say "how much."** `llm.ThinkMode` replaces `Request.Think
  *bool`, emitting `false` or `"low"|"medium"|"high"` to match the model's
  declared controls (the G-F4 qwen confound). `inference.think_level` selects
  the level; judgment phases stay forced off. `Response.Thinking` and an
  estimated `ReasoningTokens` expose the hidden trace, and the `llm_call` audit
  records both. Behavior is unchanged unless `think_level` is set. Proofs:
  `TestChatForwardsSeedAndFormat`, `TestChatAccountsReasoningTrace`.

### Horizon budget — 2026-10-29

- **A ledger, not a per-job allowance.** Migration 0031 adds
  `budget_windows`/`budget_grants`; `internal/budget` implements the fixed
  window, the interactive reserve, and reserve/settle/release. Admission runs
  before the execution slot, so a deferred job waits without holding it, and
  settlement closes the grant with measured token spend on every terminal path.
  `limits.max_tasks_per_hour` is enforced at the same gate. The ledger is inert
  while both ceilings are 0. [ADR-0091](docs/adr/0091-horizon-budget.md); proofs:
  `TestReserveSettleRelease`, `TestHorizonAdmissionDefersThenSettles`.

### Diagnostics — 2026-10-29

- **`bonsai-2:9b` quantization screen: 2/6 on the X-code slice.** Same six tasks
  and host runtime as the `ornith9b` diagnostic, but Q2_0 instead of Q4_K_M. On
  the two tasks both solve it is ~9% faster and ~25% cheaper, but it fails
  `repo-ratelimit` and `interpreter` and times out `sqlite-migration` at the
  20-minute job budget. Quicker when right, slower when wrong; accepted outcomes
  per budget is the metric. [Findings](docs/probes/bench-xcode-p0.md).

### Design — 2026-10-29

- **Task analysis sets a contemplation budget the loop revises.** Proposed
  [ADR-0090](docs/adr/0090-task-analysis-contemplation-budget.md): Phase 1
  emits units, per-unit `direct`/`deliberate`, and a falsifier; the evaluation
  checkpoint settles, refines, reframes, probes, defers, or abandons; refine is
  capped at one per unit, after which a repeated failure changes the frame rather
  than the reasoning allowance. The per-job allowance is allocated from a
  horizon budget, not a fresh pot, and horizon exhaustion defers instead of
  failing — the soak is a measurement instrument, not the operating mode. The
  ledger, reserve, and deferral rules are
  [ADR-0091](docs/adr/0091-horizon-budget.md): tokens are the accounting unit,
  wall time is the cap, background work cannot touch the interactive reserve,
  and a benchmark must declare a budget and report whether it bound. Not
  implemented; inert until `inference.think: auto`.

### P0 reliability — 2026-10-28

- **Comparison guard diagnostics.** The `comparison` event now carries the
  §19.3 guard's exact inputs (pre/post winner, threshold, `has_previous`, final
  record pass/confidence/better, final verifier application) and the benchmark
  collector records them, so a row that passed the external check but ended
  `failed` is explainable from `results.json` alone. `tools/bench/report` gains
  a decision-diagnostics table. Proof: `TestLoadComparisonDiagnostics`.
- **A job panic is contained to one job.** `Engine.Run` recovers a phase panic,
  records `job_panicked` with the phase and a bounded stack, fails the job,
  captures a runtime-error correction, and stops its pod. The daemon keeps
  running. [ADR-0086](docs/adr/0086-job-panic-containment.md); proof:
  `internal/engine/panic_test.go`.
- **A missing data schema fails loudly.** The probe previously omitted
  `data_schema` when the declared schema path could not be read, silently
  disabling the engine's only deterministic data verifier. It now errors the
  row. Proof: `TestDataSchemaForFailsLoudly`.
- **Data tasks see their schema.** The operator-supplied JSON Schema now renders
  in pinned prompt tier 2; the model no longer has to call `context_swap` (which
  it cannot) to discover the contract. The `data` verifier accepts a single
  fenced/prose-wrapped JSON value, matching the benchmark's `json_extract`, so
  the engine and the independent scorer agree. [ADR-0070 amendment](docs/adr/0070-declared-checks.md);
  proofs: `TestDataSchemaIsPinnedAndRendered`,
  `TestDataSchemaExtractsFencedAndProse`, `TestRun_DataArchetypePromptIncludesSchema`.
- **Code jobs see a repository working set.** Ranked project chunk bodies now
  render in pinned prompt tier 3 for code jobs (`working_set_mode: auto`),
  hard-capped at 32 KiB / 8 chunks and never sliced. Retrieval is the existing
  FTS5/vector retriever; no model call and no model-invoked tool. The section
  is framed as data, and `working_set_sourced` records what was published.
  [ADR-0083](docs/adr/0083-repository-working-set-pack.md); proofs:
  `TestRepositoryWorkingSetIsPinnedAndDeduped`,
  `TestWorkingSetIsAutoForCodeOnly`, `TestContextProviderWorkingSet`.
- **Diagnostics-only `bonsai9b` model label.** `bonsai-2:9b` (Qwen3.5 9B,
  262k context, Q2) is selectable for focused screens via
  `-model bonsai9b`, but is deliberately outside `probeModels` so the frozen v2
  roster and protocol tests are unchanged.
- **Checksummed release + install path (F8 first slice).** `make release` builds
  a host-native tarball and `SHA256SUMS`; `install-release.sh` verifies the
  checksum before installing, writes the Core config, checks/pulls the images,
  and starts the Core Pod. `-check-only` is the release smoke. Signatures and
  auto-update remain 1.0.0 distribution work. [install-release.md](docs/install-release.md).
- **Artifact review queue (F4 first slice).** Accepted artifacts can be reviewed
  with a score, rubric, note, and provenance; the blinded queue lists accepted
  artifacts with no review. API and artifact page share the store. Migration
  0030 adds `artifact_reviews`. [ADR-0089](docs/adr/0089-artifact-review-queue.md);
  proofs: `TestReviewQueueAndCreate`, `TestArtifactReviewRoundTrip`.
- **Project interview + plan gate (F3 first slice).** A metadata-only project
  has a resumable, archetype-specific interview and a deterministic plan built
  from the goal, criteria, test command, and answers. The first job starts only
  on approve or skip; re-approval reuses the existing job. API
  (`/projects/{id}/interview`) and UI
  (`/ui/projects/{id}/interview`) share the state. Migration 0029 adds
  `project_interviews`. [ADR-0088](docs/adr/0088-project-interview-plan-gate.md);
  proofs: `TestInterviewIsResumableAndApproves`,
  `TestInterviewPlanApprovalStartsWork`, `TestProjectInterviewPage`.
- **A single-file candidate is staged under the module its test imports.**
  `from exprlang import …` now writes `exprlang.py`, not `solution.py`; dotted
  modules are left alone rather than misnamed. This closes the Core rerun's
  `ModuleNotFoundError` class without editing the frozen corpus. Proof:
  `TestCandidateModuleName`.
- **A code prompt includes the verification command.** The resolved test
  command is rendered in the pinned task section, so a test that imports
  `migrator.py` no longer hides the required module name from the model. This
  is a fairness fix for the `x-code-sqlite-migration` finding, not a corpus
  edit. Proofs: `TestTaskContextShowsVerificationCommand`,
  `TestRun_CodeArchetypeUsesConfiguredTestCommand`.
- **Core Pod benchmark wiring fixed.** The generated benchmark config now sets
  `job_pod.scratch_host_dir` and the Core runner mounts it, so a Job Pod can see
  the staged repository snapshot. Without this the Core run failed code tasks
  that passed on the host, because the Podman machine could not see the Core
  container's state path. Proof: `make bench-core-focused` (Core Pod run).
- **Focused X-code diagnostic: 4/6, up from 0/6.** The P0 working-set pack was
  injected in every code job (45 chunks / 12.4 KiB total); four of six X-code
  tasks passed their external checks, including both held-out tasks. The clean
  Core Pod rerun with the scratch mount and inferred module filename produced
  **3/6**; sqlite-migration now reaches its assertions and threadpool no longer
  hangs. Both remaining failures are candidate logic, not missing context. The
  read-only recon loop is deferred. [Findings](docs/probes/bench-xcode-p0.md).
- **One project-create path for API and UI.** `internal/firstuse.Create` now
  owns create → execution override → bounded pre-index → first job → enqueue →
  audit. The API and UI adapt their indexer seams to it, so the first-use form
  and the CLI/API cannot drift. Proofs: `internal/firstuse` tests; the existing
  API pre-index and UI handler tests remain green.
- **A state-dir evidence reducer.** `athanor-probe evidence -state-dir <dir>`
  reads a daemon state directory and writes `results.json`/`results.csv`/
  `report.md` in the same shape as the soak, using the existing telemetry,
  verification, candidate, and outcome reducers. This is the first F5 slice:
  real use and soaks now share one report path. Proof: `TestEvidenceRows`;
  live run over a retained 80-job state dir.
- **A loopback `/status` snapshot.** `GET /status` reports the daemon version,
  uptime, goroutines, freeze state, job counts by state, and active alarms on
  the same loopback listener as `/healthz` and the UI. It is unauthenticated by
  design (local API posture); a server without a provider answers 503. Proofs:
  `TestStatusSnapshot`, `TestStatusUnconfigured`.
- **The Core Pod has an executable smoke.** `make core-smoke` boots the image,
  waits for `/healthz`, creates a metadata-only project, checks `/ui`, and tears
  down its own container/volumes. A CI job builds both images and runs it, so
  the supported runtime is no longer tested only by hand. Proof:
  `scripts/core-smoke.sh` (local run 2026-10-28).
- **Cancel is cooperative and terminal.** The UI/engine cancel path cancels a
  per-job phase context, commits `cancelled` from the job goroutine, audits
  `job_cancelled`, and stops the pod instead of letting a long LLM or test call
  run to completion. `EnqueueContext` makes the concurrency wait cancellable.
  [ADR-0087](docs/adr/0087-cooperative-job-cancellation.md); proof:
  `TestCancelStopsRunningJob`.
- **The active/dormant swap runs in the normal code loop.** A code job now
  seeds the top-ranked project chunk through `ChunkStore.Swap` (byte-exact,
  persisted) before reading the active chunk; the rest of the pack follows.
  `active_chunk_swapped` audits the chosen chunk. [ADR-0083 amendment](docs/adr/0083-repository-working-set-pack.md);
  proofs: `TestWorkingSetIsAutoForCodeOnly`,
  `TestContextProviderWorkingSet`.
- **Compacted project memory reaches prompts.** The engine now queries the MCE
  retriever for project-scoped compacted memos and renders them in tier 5
  (`memory_in_prompt: true`, top-K 8), audited as `memory_injected`. This closes
  the write-only memory gap: daydream consolidation now has a consumer.
  [ADR-0085](docs/adr/0085-memory-in-prompt.md); proof:
  `TestMemoryReachesEpisodicTier`.
- **Benchmark MCE mechanism metrics.** The probe now reduces dormant-index
  rows, working-set chunks/bytes, memory hits/bytes, compaction source/result
  bytes, and split KV warn/critical counts from the event log. This is the
  ADR-0075 sensitivity requirement: a change to the MCE is reportable, not
  invisible. Proof: `TestFillTelemetry`.
- **Synthesis keeps a verified candidate for every hard-verifier archetype.**
  The ADR-0068 fallback was code-only; a text job could pass every declared
  check at the candidate stage yet fail after synthesis, while the benchmark's
  external check passed. The fallback now covers code tests, declared
  text/document checks, and the data schema. [ADR-0068 amendment](docs/adr/0068-synthesis-keeps-passing-candidate.md);
  proof: `TestSynthesizeFallsBackForDeclaredChecks`.

### First-use fixes — 2026-10-27

- **The host binary's default `-state-dir state` now works.** The daemon
  resolves it to an absolute path before building a Job Pod spec, so the staged
  repository mount no longer fails with `RepoDir must be absolute`. The Core
  Pod's absolute state path is unchanged.
- **A repo-backed project's first job sees its repository.** `project create
  -repo` runs one bounded index pass before enqueueing the first job, audits a
  `repo_preindex` row under `context`, and reports the summary in the CLI. A
  failed or timed-out pass is a warning, not a block; the full pass remains
  `athanor index`.
- **A follow-up job can be accepted.** A hard verifier pass at or above the
  previous accepted artifact's average score now sets `better_than_previous` on
  the final record, so the §19.3 guard honors a comparison judge's `new` when
  the deterministic edge backs it. A previous with no evaluation history still
  downgrades, preserving the conservative contract.
- **Code generation is told to preserve existing code.** The code instruction
  now requires preserving unrelated public functions, classes, tests, and
  documentation; a follow-up job had dropped a previously accepted function.
- **A first-use project form in the local UI.** `/ui/projects/new` creates a
  project, applies the test command, runs the same bounded pre-index, and
  starts the first job; the dashboard and projects page link to it.
- **Follow-up goals from the project page.** A project page submits a goal and
  its criteria, creates the task/job, and redirects to the watch view, so the
  human loop stays in the GUI.
- **Artifact content is viewable.** `/ui/artifacts/{id}` renders the accepted
  bytes from the project and watch pages, so review is not limited to status
  and diffs.
- Verified end to end on a three-file Python repository: pre-index (3 files /
  8 chunks) → planning → 3 candidates → self-refine → synthesis → comparison →
  accepted. A later goal was accepted on the deterministic better-or-equal
  edge.

### Benchmark v2 — first full run (2026-10-25)

- **30/41 deterministic (73%)** on the canonical 9B set: **H 24/26 (92%)**,
  **X 6/15 (40%)**, held-out 6/10, tuning 24/31; code 12/18 (all H; X code
  0/6), document 13/13, text 5/5, data 0/5. **12/12 code accepts were
  deterministic** (no LLM judge). 1 h 39 m, 763k tokens.
- **Harness fix found while running:** `project create` now starts its first
  goal (M9-T5), but the probe also submitted the same goal, creating two jobs
  per task. The probe now creates with `start: false`; the contaminated run is
  archived, not evidence.
- **Audit fix:** event writes are detached from a canceled phase context, so a
  deadline no longer loses the post-mortem row.
- Findings: [bench-v2-findings.md](docs/probes/bench-v2-findings.md); raw
  outputs: [runs/bench-v2-20261025](docs/probes/runs/bench-v2-20261025/).

### Truth, on-ramp, and hardening — 2026-10-24

- **Engine-executed tools are now stated honestly** ([ADR-0080](docs/adr/0080-engine-executed-tools.md)):
  the prompt no longer promises a model-invoked tool interface; it lists the
  operations the Core may run and requires artifact-only output. The Dormant
  Index no longer invites a `context_swap` tool call. A tool-call transcript is
  the failure class the v1 audit found (`text-e-bio`).
- **Configuration honesty** (M9-T2a): `limits.max_concurrent_fetches` is
  enforced; fields that are parsed but not enforced now reject a non-default
  value (`limits.max_tasks_per_hour`, recovery counters, research floor,
  dormant security toggles, etc.); `default_backend: cloud` is accepted but
  warns that no cloud client exists; a drift gate
  (`internal/config/drift_test.go`) fails on a new dead knob.
- **A code project starts ready to test** (M9-T4, [ADR-0081](docs/adr/0081-code-archetype-tool-defaults.md)):
  code tasks carry `execute_code`, `run_tests`, and `lint` as a per-task
  default; the daemon-wide default stays empty.
- **`project create` starts its first goal** (M9-T5): no more unrun task;
  `start: false` creates metadata only.
- **Doc-truth sweep** (M9-T3): mounts, token lifetime, recovery fields,
  `O_NOFOLLOW`, artifacts/git wording, cloud status; new
  [claims table](docs/claims.md).
- **Coverage floors** for engine/store/config/MCE/scheduler/API/UI/project/
  evaluation (M9-H1); **trust-boundary docs + 0.0.0 audit checklist** (M9-H2).
- **Repository working set (C1, [ADR-0082](docs/adr/0082-repository-working-set.md)):**
  a project's tracked files are staged with `git archive HEAD` (secrets and
  symlinks skipped, 256 MiB cap), mounted read-only at `/workspace/repo`, and
  copied into a writable `/tmp/work` overlay before `execute_code`/`run_tests`
  so candidates run against the real project. In Core Pod mode
  `job_pod.scratch_host_dir` is the host-visible bind for the snapshot source.
  The snapshot is removed on terminal state; the tmpfs budget is
  `job_pod.tmpfs_mb` (256 MiB default). **Proven end-to-end** by a Core Pod
  `pytest` that asserted the `/workspace/repo` mount; the job completed and
  committed its artifact.
- **Core Pod is the install/start runtime** (M9-P1): `scripts/install.sh`
  builds the Job Pod and Core images if missing, writes a Core config
  (`athanor init -core` with `job_pod.token_host_dir`), starts the container,
  and waits for `/healthz`; `athanor start` defaults to the Core Pod and
  `-host` is the explicit development escape hatch. `--service` writes a unit
  that supervises the container. Smoke-verified on macOS/arm64 (image build,
  start, health); `backup`/`restore -container` work against the state volume
  (verified live), and a boot scratch sweep removes orphaned repo snapshots.
- **Baseline evidence:** [0.0.0-baseline](docs/verification/0.0.0-baseline.md)
  — `make check` green, 64.7% whole-tree coverage, measured state growth,
  v2 6-task smoke status.

### Benchmark v2: the hard H/X corpus — 2026-10-18

- **v2 is the 0.0.0 instrument** ([frozen-corpus-v2.md](docs/frozen-corpus-v2.md),
  [ADR-0075 amendment](docs/adr/0075-frozen-corpus-compass.md)): **41 hard H/X
  deterministic tasks, no E/M**, plus 4 memory and 6 human-review tasks. 10
  deterministic + 3 memory + 3 human held out. The v1 80-item corpus remains the
  **pilot**.
- **X code:** repo rate limiter, three-bug pipeline hunt, expression-language
  interpreter, three-way merge, bounded thread pool, and a transactional SQLite
  migration runner. All 18 code references are executed by the v2 test.
- **Fairness fixes:** `json_extract` (a correct fenced JSON answer is scored),
  `must_contain_any` (refusal variants), and **external candidate scoring**
  (`bestCandidateArtifact`) so a non-code task is judged by its own checks, not
  by the engine’s accept. The pilot audit is in
  [bench-v1-findings.md](docs/bench-v1-findings.md).
- **Versioned freeze:** `eval/bench/v2/CORPUS.digest`,
  `make corpus-check-v2`, and `make bench-full`/`bench-memory` default to v2;
  `BENCH_DIR=eval/bench` runs the v1 pilot.

### Memory sequences + airlock scanners — 2026-10-17

- **`probe memory` + `make bench-memory`**: the three correction/insight scripts
  run end-to-end (project → correction/insight → later job → injection check
  from the event log). The compaction script is **partial**: the multi-turn
  filler driver is pending, so the later task runs but is never marked pass.
- **New internal surfaces the sequence needs:** `PATCH /projects/{id}/execution`
  (a different test command per step; the engine reads it per job) and
  `POST /strategy/insights` (an operator-authored active insight on the same
  prompt channel as mined insights).
- **ClamAV 1.4.3 + YARA 4.2.3 are in the Core image**, with a baked 108 MB
  ClamAV signature DB. The `scanner:clamav:absent` egress block is resolved on
  the next Core Pod start; Job Pods remain scanner-free and isolated.

### F1: the benchmark runs on the Core Pod — 2026-10-17

- **Rootless Podman is verified** on the reference macOS host; `jobpod`,
  `core`, and `bench` images build; the Core Pod boots, answers `/healthz`,
  spawns a Job Pod, runs a code test, and accepts the artifact.
- **Core Pod fixes found by the end-to-end run:** `CONTAINER_HOST` baked into
  the image (the client was trying overlay-over-overlayfs), `git` added,
  `serve -container` allows the container wildcard while the host publishes only
  loopback, and the internal API client uses loopback rather than the wildcard
  Host header. Job Pods get the token from a **host-visible** bind
  (`job_pod.token_host_dir`), because the remote Podman cannot see the Core
  container's state path.
- **The state DB must be a named volume on macOS.** Host-binding `state/`
  corrupts SQLite/WAL over virtiofs (`file is not a database`); only the token
  directory is host-bound.
- **Probe attach:** `-external` + `-state-dir`; `scripts/bench-core.sh` and
  `deploy/bench.Containerfile`; `make bench-full` runs the 70-task slice inside
  the Core Pod. `make bench-full-host` is the dev-only host path.
- **Verified smoke:** 6 tasks in ~14 min, 3 pass / 3 fail; the failures are real
  model behavior (a Node `package.json` instead of the Python refactor; prose
  instead of JSON), not harness defects. The first 70-task slice is running.

### Benchmark protocol: one persona set, a ≤12 h slice, pinned models — 2026-10-17

- **The full benchmark runs on ONE canonical persona set**, not a model sweep.
  [`eval/bench/protocol.yaml`](eval/bench/protocol.yaml) pins the five roles,
  model tags **and Ollama digests**, temperatures, context targets, inference
  parameters, embedding model, job-pod/Core Pod images, and the run shape.
  Changing any of them is a new benchmark version
  ([ADR-0075 amendment](docs/adr/0075-frozen-corpus-compass.md)).
- **Full slice = one pass, ≤ 12 h.** `-passes 1` plus a 12 h cap checked between
  tasks; a capped run that hits the cap is marked incomplete rather than
  overrunning. The expected time on the 9B reference is ~3–5 h, not weeks.
- **Onboarding/leaderboard = a 12-task anchor**, one **single-shot** pass per
  pinned model, ≤ 12 h total (`make bench-anchor`). The leaderboard aggregates
  anchor runs; it is not a second benchmark.
- **Model digests are enforced:** `make bench-verify` refuses a run when a tag
  has moved. The MCE's vector half is now enabled in the probe config
  (`memory_embedding_model: nomic-embed-text`), so retrieval is hybrid rather
  than silently FTS-only.
- New: `eval/bench/anchor.yaml`, `protocol.yaml`, the `verify-models` command,
  `-passes`, `-anchor-tasks`, and `make bench-full|bench-anchor|bench-verify`.

### Benchmark v1 authored — 80 items — 2026-10-17

- **Frozen benchmark v1** ([ADR-0075](docs/adr/0075-frozen-corpus-compass.md),
  [docs/frozen-corpus-v1.md](docs/frozen-corpus-v1.md)): **70 deterministic
  tasks** (code 30, document 16, text 12, data 6, adversarial 6; E13/M31/H26)
  plus **4 memory scripts** and **6 human-review tasks**. **20 of 80 are held
  out** (25%), and every task carries `context_demand`
  (`short|long|repo|memory`).
- **Proof, not assertion:** `eval/bench/reference.yaml` holds a reference
  solution per code task, and `TestBenchCodeReferences` runs every real
  `test_command` against it. `corpus_v1_test.go` pins the composition, unique
  IDs, fixture/schema existence, and the held-out share.
- **Stronger data checks:** `array_length`, `array_unique_by`,
  `array_sorted_by`, and `json_field_matches` — the JSON-Schema subset cannot
  pin count, order, uniqueness, or a timestamp format.
- **Freeze enforced:** `make corpus-check` verifies
  `eval/bench/CORPUS.digest` over the three YAMLs and every fixture;
  `make soak-smoke` is the 6-item engine-surface subset.
- **Soak harness fix:** the ladder skips only on a `complete` marker, not
  `report.md` — an interrupted run also writes a report, so the old rule
  silently skipped partial models.

### Plan: the media verifier is pure Go — 2026-10-17

- **No `os/exec`, no `ffprobe`, no external binary.** Images use the Go stdlib
  (PNG/JPEG/GIF; WebP needs `golang.org/x/image`); audio/video metadata needs a
  pure-Go parser and a project-allowlist decision. Unsupported formats are
  reported as unsupported, never silently passed
  ([docs/media-verifier.md](docs/media-verifier.md)).

### Plan: no skills runtime (ADR-0079); 1.0.0 roadmap + media verifier — 2026-10-17

- **External skills/plugins/MCP are unnecessary by design** — not deferred.
  Every need they serve has an internal, measured equivalent
  (personas/prompt/context, corrections, MCE, built-in tools, DAG/scheduler,
  selection/escalation); an external layer would duplicate them with less
  attribution, more risk, and would compete with the mechanisms that improve
  Athanor. **Hyper-customization is configuration + adaptation**; a missing
  capability becomes a built-in tool. The internal tool envelope is an internal
  contract, not a plugin protocol
  ([ADR-0079](docs/adr/0079-no-skills-runtime.md)). ARCHITECTURE §26 is marked
  superseded and `SECURITY.md` records the boundary.
- New [docs/1.0.0-plan.md](docs/1.0.0-plan.md): bounded workstreams (first-class
  GUI, validation/self-improvement, benchmark, trust, distribution, portfolio,
  media verifier, observability), the acceptance set, order/dependencies,
  out-of-scope, risks, and the freeze rule.
- New [docs/media-verifier.md](docs/media-verifier.md): deterministic structural
  checks (image/audio/video/metadata/safety), a Core-side trust boundary (a pod
  cannot certify its own artifact), the tooling decision (pure-Go parser vs a
  named `cmd/` ffprobe adapter), and "unsupported is reported, never silently
  passed."
- `docs/1.0.0-direction.md` and `ROADMAP.md` §10 updated.

### Plan: GUI is a soft 0.0.0 goal; first-class GUI is the 1.0.0 focus — 2026-10-17

- **0.0.0 requires a functional first-use GUI flow** (onboarding, project +
  plan, presentation, review, digest); **first-class GUI polish moves to
  1.0.0**.
- New [docs/1.0.0-direction.md](docs/1.0.0-direction.md): the **five musts**
  (first-class GUI, validated self-improvement, a mature MCE-sensitive
  benchmark, trustworthiness, distribution) plus three **committed additions** —
  **portfolio/multi-project**, the **deterministic `media` verifier**, and full
  **Statistics/Memory-Browser views** — and a draft 1.0.0 acceptance set.
  Skills/MCP/plugin ecosystem, Browser Mode, the cloud credential broker,
  Exploration Paths, adversarial self-critique + tree search, and Windows/WSL
  are deferred to 1.x.
- Updated `docs/0.0.0-plan.md` (§2b soft-goal note, §4 bar, §10 direction),
  `ROADMAP.md` §10, and `docs/first-use.md`.

### Plan: the frozen benchmark — not the soak — is the controlled study — 2026-10-17

- **Corrects the instrument.** The controlled study is the **benchmark** — task
  set + procedure + **external scoring** — frozen at **x.0.0** and unchanged
  until **(x+1).0.0** ([ADR-0075](docs/adr/0075-frozen-corpus-compass.md)). The
  **soak** is one run shape (endurance); the **matrix** is the capability run
  shape. Freezing a soak says nothing about whether a change improved real
  performance.
- **MCE sensitivity is a requirement.** The task set must contain
  context-heavy tasks and multi-session memory scripts, and every run must
  report mechanism metrics (retrieval hit/attribution, context tokens, KV
  pressure/evictions, compaction fidelity, tokens, latency) alongside outcomes,
  plus a within-version A/B of config toggles.
- **No self-grading in the headline.** The headline metric uses the frozen
  external checks/tests; the engine's own verifier/judge is reported separately.
- `docs/frozen-corpus-v1.md` reworked: the v1 target of 70 deterministic tasks
  (**38% code, context-heavy strata**), plus 4 memory scripts and 6
  human-review tasks; procedure and scoring are part of the freeze.
- Docs corrected: ADR-0075, `docs/0.0.0-plan.md`, `AGENTS.md`, `ROADMAP.md`,
  `README.md`, `docs/soak-m7.md`.

### Plan: first-use workflow, Core Pod-only runtime, and the two-day cycle — 2026-10-17

- **0.0.0 gains a bounded first-use quality addendum (F1–F8).** The first real
  use is now part of the acceptance set: the **Core Pod as the only supported
  runtime** ([ADR-0078](docs/adr/0078-core-pod-only-runtime.md)), an onboarding
  qualification ladder, a project interview + approved plan, a
  presentation/review queue, an evidence reducer over a state dir, the
  **two-day cycle** ([ADR-0077](docs/adr/0077-two-day-cycle.md)), a frozen corpus
  v1, and a `curl` installer. Workflow + runbook:
  [docs/first-use.md](docs/first-use.md); plan: `docs/0.0.0-plan.md` §2b.
- **The soak is the per-major controlled study.** A corpus is cut at **x.0.0**
  and never edited until **(x+1).0.0**; the soak runs the **Core Pod**; a smoke
  subset on engine-surface changes and the full corpus pre-tag; not CI and not a
  release gate ([ADR-0075](docs/adr/0075-frozen-corpus-compass.md)).
- **Real use is the primary development signal.** Beta IRL use of 0.0.0
  candidates begins now; the frozen soak validates it
  ([ADR-0076](docs/adr/0076-continuous-evidence.md)).
- Docs updated: `docs/first-use.md` (new), `docs/0.0.0-plan.md`, `ROADMAP.md`,
  `AGENTS.md`, `ARCHITECTURE.md` §32, `README.md`, `docs/soak-m7.md`,
  `docs/m7-gate-g7.md`, `docs/deploy-core-pod.md`, `docs/evidence-pipeline.md`,
  `docs/frozen-corpus-v1.md`, ADR-0075/0076, and new ADR-0077/0078.

### Fix: soak robustness — duplicate file blocks and truncated verdicts — 2026-10-17

- **A model that restates a file no longer fails the candidate.**
  `toolenvelope.ParseFileMarkers` merges duplicate `=== FILE: path ===` blocks
  **last-wins** (`mergeLastWins`) instead of returning `ErrDuplicatePath`;
  stored manifests (`DecodeFiles`/`EncodeFiles`) stay strict, so a corrupt blob
  is still rejected. Found by the 0.0.0 ladder's `granite3b` run, where a
  repeated `solution.py` block hard-failed evaluation. Test:
  `TestParseFileMarkersDuplicateLastWins`.
- **A truncated verdict is salvaged, not fatal.** `extractVerdictObject` now
  repairs a JSON object cut off at `max_output_tokens` — close an open string,
  drop a dangling separator, close open containers (and drop the last top-level
  member if needed) — and reports `json (truncated→salvaged)` as a coercion, so
  a degenerate repetition loop yields a normal rejection instead of failing the
  job. An unrecoverable truncation still errors, and the error message is
  bounded. Test: `TestParseVerdictJSON_TruncatedSalvaged`.

### Tooling: one-hour mini soak + `config` preflight fix — 2026-10-16

- **`make soak-mini`** runs a 1-hour validation soak — the fast 9B model, the
  `full` arm, the bench corpus, one `kill -9` at 20m — exercising the whole
  ADR-0073 harness end to end (quality, telemetry, leaderboard, conformance
  scenarios). Overridable via `MINI_SOAK_*`; documented in `docs/soak-m7.md`.
- **`make soak-ladder`** runs the full 10-model roster time-boxed — one soak per
  model (single-slot residency) into a common tree, then one merged report — for
  a model-comparison leaderboard. `SOAK_LADDER_HOURS` sizes the window,
  `SOAK_LADDER_ONLY` narrows the task set, and kill injection is off so models
  see identical conditions.
- **`probe config -arm full` works.** The generated-config preflight used the
  headline-pair arm lookup and rejected the ablation/soak arms
  (`bestof3|reflect|full`) that `run`/`soak` accept; it now resolves the full
  arm set.

### Attempt-level escalation (ADR-0074) — 2026-10-16

- **A retry of a failed task climbs a fixed escalation ladder instead of
  re-rolling the same configuration.** The compute plan gains an attempt
  dimension: `policy.Features.Attempt` is a job's 1-based index among its task's
  jobs, and `policy.Escalate` applies the shipped ladder — attempt 2 raises the
  phase wall-time budget (1.5×, capped 2.5×), attempt 3 candidates to the hard
  ceiling, attempt 4 the reflection budget, attempt 5 swaps generation/synthesis
  to the `alternative` persona, attempt 6 nudges the generation temperature,
  attempt 7 appends a retry prompt directive — each rung only raising *toward* a
  configured bound. The engine honors the new knobs in `call`: `planBudget`
  scales each phase's budget, `planTemperature` adds the delta to generation
  phases only (judgment phases keep their determinism), and `planInstructions`
  appends the directive. The **first attempt is never escalated**, so first-pass
  corpus/soak benchmarks are unaffected, and the scheduler's existing retry loop
  drives the ladder automatically with no new seam. Tests:
  `internal/policy/escalate_test.go`, `internal/engine/attempt_test.go`; decision:
  `docs/adr/0074-attempt-escalation.md`. The learned selector over the ladder
  (ADR §4) and soak per-attempt curves are follow-ups.

### Soak: combined validation harness — telemetry, leaderboard, conformance (ADR-0073) — 2026-10-16

- **The soak reduces the event log instead of discarding it.** The engine
  already emits per-call `phase`/`persona`/`model`/token counts and its lever
  counters; the probe read only one aggregate row per job. It now reduces each
  job's events into per-phase/per-persona calls and tokens plus repairs,
  reflections, divergence re-rolls, candidate raises, KV pressure, context-floor
  violations, corrections/notes injected, and the git-as-undo outcome — carried
  in `results.json`, new `results.csv` columns, and report tables.
  `tools/bench/telemetry.go`.
- **A per-model leaderboard.** `report.md` gains a grounded leaderboard — pass
  rate, tokens per passing job, wall-time p50/p95, calls/job — so a results tree
  from `soak` or `run` answers "which model should I run". The soak runbook
  documents the full-ladder benchmark (one soak per model under a common tree,
  then `report` + `measure`). `tools/bench/leaderboard.go`.
- **Conformance scenarios.** The soak drives end-to-end scenarios against the
  live daemon and folds a pass/fail matrix into the report: the §22 freeze
  switch, the UI pages + SSE stream, an approved push to a **local bare remote**,
  and the §23.4 **backup → restore** cycle — all offline, each added only when it
  proves something no existing gate proves. `tools/bench/scenarios.go`;
  decision: `docs/adr/0073-soak-validation-harness.md`.

### Fix: single-slot execution (ADR-0072) — 2026-10-16

- **One job, one model, one pod at a time.** Job concurrency was configurable
  (default 2) and the `autonomous` power profile raised it to **4**, while
  nothing in Athanor serialized inference — `limits.max_concurrent_llm_calls`
  was documented but never read — and single-model residency was left entirely
  to Ollama's `OLLAMA_MAX_LOADED_MODELS=1`. An idle-on-AC daemon could therefore
  run four jobs against one resident model, thrashing it.
  `PowerManager.MaxConcurrentJobs` is now **1** for every profile,
  `limits.max_concurrent_jobs` defaults to **1**, and the Ollama client enforces
  `max_concurrent_llm_calls` as a real process-wide limiter (default 1). The
  intended mode — the largest model resident at the largest context, one request
  at a time — is now a guarantee. Tests: `internal/power/manager_test.go`
  (single-slot invariant), `internal/llm/client_test.go` (call serialization);
  decision: `docs/adr/0072-single-slot-execution.md`.

### Fix: git-as-undo containment (ADR-0071) — 2026-10-16

- **Git-as-undo no longer escapes to a parent repo, moves the operator's HEAD,
  or hangs on a GPG prompt.** A 0.0.0 soak staged fixture copies (no `.git`)
  inside the developer's worktree, so the adapter's `git checkout -b athanor/<id>`
  resolved the nearest ancestor `.git` — creating and checking out agent branches
  **in the athanor repo itself** and forcing a `main` reset to recover. The
  adapter now requires `repository_path` to be a git worktree root
  (`ErrNotRepoRoot`, fail closed), commits through an **ephemeral worktree**
  (`git worktree add`/`remove`) so the checked-out branch and working tree are
  never disturbed, and disables signing and terminal prompts on every git call.
  The probe roots each staged fixture copy as its own git repository, and its
  fixture commit passes `--no-gpg-sign` / `commit.gpgsign=false` — a global
  `commit.gpgsign=true` previously blocked the run on a pinentry prompt. Tests:
  `cmd/athanor/git_client_test.go`, `tools/bench/repo_source_test.go`;
  decision: `docs/adr/0071-git-as-undo-containment.md`.

### Probe: heterogeneous per-role models + DAG mode (soak) — 2026-10-16

- **A run can mirror a real deployment.** The soak accepts `-roles
  main=…,tall=…,security=…,alternative=…,wide=…` so a user's different models
  per role are exercised (generation, planning, summarizer, and the cross-family
  judge), and `-dag` enables `execution.dag_decomposition`: each goal is
  decomposed by the `tall` persona and run through the M6 dependency scheduler.
  `probeConfigYAML` resolves each role's model and declared family;
  `parseRoleModels` errors on a typo rather than silently falling back to
  `-model`; the probe now waits for every scheduled job of a decomposed goal and
  aggregates. Tests: `tools/bench/rolemodels_test.go`.

### Fix: bounded MCE summarizer output (soak stall) — 2026-10-16

- **Repository indexing no longer runs away.** The `wide`-persona summarizer
  (`cmd/athanor/mce_adapter.go`) called `llm.Chat` without `MaxTokens`, so
  Ollama's `num_predict` was unset and an unstopped model produced thousands of
  tokens per chunk — 13k tokens over ~3.5 min observed during the 0.0.0 soak —
  making `POST /projects/{id}/index` take minutes per file and stalling the soak
  job loop between tasks. The request now caps output at `maxSummaryTokens`
  (256); a one-line Dormant Index summary needs far less. Test:
  `cmd/athanor/mce_adapter_test.go`.
- **The probe bounds its API calls.** `tools/bench`'s `apiCall` now uses
  a client with a 20-minute timeout, so a wedged handler surfaces as an error
  row instead of hanging the soak loop forever.

### Probe: non-code fixture injection (soak data quality) — 2026-10-16

- **Document/text/data fixtures reach the model.** The probe consumed a bench
  task's `fixture:` only for `code` (staged into the Job Pod via
  `fixture_path`). A non-code fixture — the "provided module/source" a
  document/text/data goal refers to — was never shown to the model, so those
  tasks (7 of the 15-task bench set) could only fail, wasting soak cycles and
  skewing the quality readout. The probe now indexes a non-code fixture as the
  project repository (`repoSourceFor`), so it reaches the prompt through the
  MCE working set. Test: `tools/bench/repo_source_test.go`.

### Qualification measurements: probe `measure` (M9-T2b) — 2026-10-16

- **The probe records `Measurement.Samples`.** A new `m3-t7-probe measure`
  subcommand reduces a results tree (generator accept rate over collected jobs)
  and an anchor run (judge Spearman over rated cases) into `measurements.json`
  in the `onboard.Measurement` shape, so `onboard.Route`'s `MinSamples` guard
  can act on how many samples back a score and `athanor models -qualification`
  consumes it directly. The M9 soak's 6/6 → 0/2 swing is why a single-pass
  pass@k must not swap a model on its own. Tests:
  `tools/bench/measure_test.go`.

### Model onboarding surface: `athanor models` (M9-T2) — 2026-10-16

- **`internal/onboard` gets a production caller.** `onboard.Assess` composes the
  inventory (`Inventory`) and the routing proposal (`Route`) into one value, and
  the new `athanor models` command presents the per-role picture: whether each
  configured persona's model is installed, which installed models also fit in
  memory, and — with `-qualification <file>` (per-role `onboard.Measurement`
  JSON, e.g. from the probe's anchor/generator runs) — the advisory routing
  proposal. Applying it is a config edit; the output never mutates config
  (ADR-0049). Tests: `internal/onboard/assess_test.go`,
  `cmd/athanor/cli_models_test.go`.

### Declared deterministic checks for text/document (ADR-0070) — 2026-10-16

- **The document/text acceptance edge.** `project.Execution` gains `Checks`
  (riding `execution_json`, no migration) and `internal/verify` gains a hard
  `checksVerifier` for the `text`/`document` archetypes, mirroring the
  deterministic `checks:` the `eval/bench` corpus already scored offline
  (`required_sections`, `strict_section_order`, `exact_paragraphs`,
  `min_words`/`max_words`, `forbidden_phrases`, `must_contain`, `no_headings`,
  `no_placeholders`, `min_items`). Exposed via `POST /projects` and
  `athanor project create -checks <json>`; the probe now sends each bench
  task's checks (and, for `data`, its schema) to the project so the engine
  gates at runtime, not only after the fact. ADR:
  [0070](docs/adr/0070-declared-checks.md). Tests:
  `internal/verify/checks_test.go`, `internal/project/execution_test.go`,
  `tools/bench/checks_test.go`.

### Job Pod shutdown hardening (M9 soak) — 2026-10-16

- **No orphan pods on interrupt.** Signalling the daemon mid-job could leave one
  orphan Job Pod (the F5 shutdown raced a mid-exec pod). `engine.StopPods` now
  sets a drain flag first, so a phase still in flight cannot start a new pod;
  `jobpod.Manager.Shutdown` then seals the manager (`Start` → `ErrSealed`) and
  force-removes every `athanor-job-*` container regardless of the in-memory
  map, called from `serve.go` right after `StopPods`. The M2-T5 boot sweep
  remains the backstop. Tests: `internal/jobpod/shutdown_test.go`,
  `internal/engine/pod_lifecycle_test.go`.

### Toolchain bump: Go 1.27.2 + golangci-lint v2.15.0 — 2026-10-16

- **Go toolchain → 1.27.2** (`go.mod` `toolchain` directive, every CI job, and
  the Core Pod build stage `golang:1.27.2-bookworm`).
  go1.27.1's standard library carries vulnerabilities fixed in 1.27.2 (notably in
  `html/template`, used by the UI), so the `vuln` job now scans — and builds
  with — the patched toolchain.
- **golangci-lint → v2.15.0.** The formerly pinned v2.13 reads export-data
  version 4 and cannot decode go1.27.2's version 5; v2.15.0's bundled `x/tools`
  can. The tree lints clean (0 issues) under the new linter.

### Core Pod packaging (M13) — 2026-10-16

- **Baked Core Pod config.** `deploy/core-config.yaml` now ships in the image at
  `/etc/athanor/config.yaml` (the path the image CMD loads), so a fresh
  `podman run` points Ollama at `host.containers.internal:11434` instead of the
  host-binary default `127.0.0.1`, which is unreachable inside the container.
  Previously the CMD pointed at a config that was never baked, so the daemon
  booted on defaults. Test: `internal/config/config_test.go`
  (`TestCorePodConfigParses`), `internal/deploy/deploy_test.go`.

### Prompt, logging, cron & kill-switch hardening (L5, L17–L21) — 2026-10-16

- **L5 — `TotalToken` counts joins.** Prompt assembly derives the total from the
  two assembled messages (including the `\n\n` section joins), not a sum of
  per-section estimates.
- **L20 — categories validated against the closed set.** `logging.Manager`
  rejects an unknown category even when no explicit `logging.categories` set is
  configured, so a typo cannot create a stray log file.
- **L21 — rotation does not drop an entry.** On a failed rotation rename,
  `rotatingWriter` reopens the original and still writes the entry.
- **L17 — Vixie cron day semantics.** The backup matcher accepts `7` as Sunday
  and ORs day-of-month with day-of-week when both are restricted.
- **L19 — accurate kill-switch contract.** `Freeze`/`Unfreeze` report success
  once the state is persisted (a failed audit is logged, not returned); a no-op
  `Unfreeze` on a running daemon returns nil.
- **L18 — documented freeze scope.** `Freeze` now documents that in-flight pods
  and inference run to their next phase boundary.

### Pod, gateway & API hardening (L6, L8, L9, L11–L13) — 2026-10-16

- **L11 — flag-like image rejected.** `jobpod.validateSpec` refuses an image
  beginning with `-` or containing whitespace, and `buildArgs` emits `--` before
  the image so it is always the first positional argument.
- **L12 — gateway header allowlist.** Request header sanitization is now an
  allow-list (User-Agent, Accept, Accept-Language, Accept-Encoding,
  If-None-Match, If-Modified-Since); anything else is stripped, so an unlisted
  credential header can never leave the gateway.
- **L13 — auth timing.** The internal-API middleware performs a dummy
  constant-time compare on a token-store miss so a miss does not leak job-ID
  existence via timing.
- **L8 — scanner exit-0 with output is a rejection.** `scanners.runCommand`
  requires empty stdout for a clean verdict (YARA exits 0 and prints matches).
- **L9 — configured re-fetch cap.** `gatewayToolAdapter` takes
  `network.max_response_bytes` instead of a hardcoded 10 MiB.
- **L6 — documented shell containment.** `run_tests`/`lint` comments state that
  the task-defined command is Core-resolved and the Job Pod is the boundary.

### Doctor hardening (M18, L23) — 2026-10-16

- **M18 — disk check falls back to an ancestor.** On a fresh clone the state
  dir may not exist yet; `checkDisk` now walks up to the nearest existing
  ancestor instead of warning "could not determine free disk space".
- **L23 — model matching aligned with onboarding.** `modelPresent` matches a
  bare base-name config against any installed tag (mirroring `onboard.baseName`)
  while still requiring an exact tag match for a tagged config.

### DAG, scheduler & HITL hardening (M19–M23) — 2026-10-16

- **M19 — `Ready`/`Blocked` agree on `ready`.** Both now treat a `ready` leaf as
  schedulable, removing the latent stuck-task hazard.
- **M20 — bounded phase nesting.** The DAG validator bounds the parent (phase)
  chain, not just the dependency chain, so unbounded nesting cannot pass
  `MaxDepth`.
- **M21 — duplicate dependencies rejected.** A malformed graph with a repeated
  `DependsOn` entry is refused (`KindDuplicateRef`).
- **M22 — HITL severity validated in Go.** `hitl.Repo.Create` rejects an invalid
  severity with a clear error instead of a SQLite CHECK failure.
- **M23 — stable `resume_state`.** A second `Await` on an already-awaiting job
  records the original resume state (`awaiting_from`), not `awaiting_approval`.

### Strategy analysis hardening (M14, M15, M16) — 2026-10-16

- **M14 — leave-one-cohort-out baseline.** `Mine` now compares a cohort's
  accept rate against the archetype baseline *excluding that cohort*, instead of
  a baseline a large cohort dominated.
- **M15 — real archetype on backfill.** `Backfill` derives each job's archetype
  from its project rather than stamping a synthetic `"legacy"` bucket that
  distorted per-archetype baselines.
- **M16 — unique insight per pattern.** A `UNIQUE(scope, pattern_json)` index
  (migration 0028) plus an upsert in `CreateInsight` make mining race-safe; a
  retired insight re-emerges rather than duplicating.

### Store, artifact & UI hardening (M10, M11, L14–L16, L24) — 2026-10-16

- **M11 — no orphan artifact files.** `CreateDraft`/`NewVersion` remove the
  content file on any rollback path (audit / supersede CAS / commit), so a
  retried version cannot leak a file.
- **M10 — memory-linear diff.** The UI's `lineDiff` is now Hirschberg
  (O(min(n,m)) space) with a `maxDiffLines` cap, replacing the O(n·m) matrix
  that allocated gigabytes for a large artifact pair.
- **L15 — schema-version errors propagate.** `currentVersion` returns an error
  (used by `Migrate`); `Store.Version` keeps the convenience int.
- **L16 — DSN path escaping.** `store.Open` percent-encodes `% ? # space` in the
  database path, so a path containing them no longer breaks the DSN.
- **L24 — stable backup name.** `store.Backup` captures the timestamp once.
- **L14 — documented by design.** The `events` audit columns are deliberately
  not foreign keys so the log outlives pruned entities.

### Engine hardening (M7, M8, L26–L30) — 2026-10-16

- **M7 — quorum votes decorrelated.** `runComparisonJudge` salts the derived
  judgment seed with the vote index, so `judge_count > 1` produces independent
  votes instead of near-identical ones.
- **M8 — documented precedence.** The `decidePlan` comment now states that
  `execution.policy.judge_count` is authoritative and that quorum applies to
  the comparison phase (the evaluation judge is a single advisory call).
- **L26 — nil-safe engine seams.** `call` guards a nil registry; `auditCat`
  guards a nil store.
- **L27 — corrected the `PassedTests` doc** (it is the evaluator's overall pass
  flag, not specifically "the test command exited 0").
- **L28 — re-roll discard failures audited.** The divergence re-roll no longer
  swallows `SetStatus` errors, so a below-floor candidate cannot silently stay
  `draft`.
- **L30 — removed the dead `reflecting → synthesizing` edge.** The engine always
  re-diverges after reflection; the transition table and its comment now match.
- **L29 — verified already fixed.** `strategy.Repo.CreateOutcome` is idempotent
  (`ON CONFLICT(job_id) DO NOTHING`), so `captureOutcome` cannot duplicate a row.

### Airlock hardening (M6, L7, L10) — 2026-10-16

- **L7 — base64 heuristic scans every run.** `PromptInjectionHeuristic` used
  the leftmost regex match, so a short leading run could mask a long blob later
  in the input; it now iterates all matches.
- **L10 — export path containment.** `egress.ExportPath` now routes the
  project/artifact components through `airlock/paths.Resolve`, so an unsafe id
  is an error (not a silently rewritten path); it returns `(string, error)`.
- **M6 — accurate O_NOFOLLOW doc.** Corrected the `paths.OpenNoFollow` comment
  to state that it closes the final-component TOCTOU race only, not the
  intermediate-directory race (which would need `openat2`/`RESOLVE_BENEATH`).

### Config & power hardening (M2, M12, L22, L25) — 2026-10-16

- **M2 — config bounds reject negatives.** `validateRaw` now range-checks
  `agent`, `limits`, `recovery`, `backup`, `power.daydream_*`,
  `strategy_analysis.*`, `job_pod.{pids_limit,memory_mb,cpus}`,
  `network.{rate_limit_per_minute,max_response_bytes}`; a typo like
  `max_concurrent_jobs: -3` fails loudly instead of loading silently.
- **M12 — unknown battery level fails closed.** With `require_ac_for_deep_work`
  on, an unknown battery reading (0) now pauses (conservative) instead of
  treating it as above-threshold; `require_ac_for_deep_work: false` still
  permits battery work outright.
- **L22 — Linux AC detection fails closed.** A battery present with no
  `AC`/`ADP` supply entry now reads as on-battery, not on-AC.
- **L25 — documented the battery threshold.** `battery_pause_threshold_percent:
  0` is "unset" (default 20); "never pause on battery" is expressed via
  `require_ac_for_deep_work: false`.

### MCE hardening (M1, L1–L4) — 2026-10-16

- **M1 — multi-owner chunk attribution.** Content-derived chunk ids mean
  identical bytes divided for two projects resolve to one id; the single
  `(project_id, job_id)` columns on `context_chunks` could only record one
  owner, so the second project's index was incomplete. A new
  `context_chunk_owners` table (migration 0027, backfilled) records every
  `(chunk, scope)` pair; `IndexForJob`/`IndexForProject`/`Owns`/`PruneSource`
  read and prune it.
- **L1 — 128-bit chunk ids.** `division.chunkID` widened from 16 to 32 hex
  chars (matching `compactionID`), removing the 64-bit birthday-collision risk.
- **L2 — nanosecond mtime.** The incremental-index skip now compares
  `ModTime().UnixNano()`, so a same-second, same-size edit is no longer skipped.
- **L3 — per-file model budget.** `RunOnce` hands each file the remaining
  model-call budget; `Enrich`/`embedSource` cap their calls, so one large file
  cannot exceed `MaxChunks` by an order of magnitude.
- **L4 — atomic dimension pin.** `SQLVectorIndex.Put` reads the pinned dimension
  and writes the vector in one transaction (atomic under the single-connection
  discipline), so two first-embeddings cannot leave mixed dimensions.

### D2/E1/E2/E3/E4 — housekeeping sweep — 2026-10-16

- **`athanor export` was a dead route (E1).** The CLI posted to a non-existent
  `/internal/v1/exports/<id>` path; it now posts to the daemon's real
  `POST /exports/<id>` route.
- **Morning Digest daydream-action count (E2).** `Daydream.Actions` scanned
  `COUNT(*)` into the aggregate field inside a `GROUP BY` loop, so it reported
  only the last group's count; it now sums across groups. Test:
  `internal/digest/digest_test.go` (`TestBuildAccumulatesDaydreamActions`).
- **Config-knob accuracy (D2/E3).** `verifier_min_fraction` and
  `min_anchor_agreement` are now documented as corpus-level F4 acceptance
  thresholds the engine does **not** enforce (the anchor floor needs a stored
  per-model calibration the daemon does not maintain); `self_refine`'s comment
  says default true (M9-T1), `max_diversity_rerolls`' comment says default 0,
  and `judge_mode`'s comment notes verifier is the default.
- **CI doc (E4).** DEVELOPMENT.md now describes the `integration` job as the
  required check it is, not a `continue-on-error` job.

### D1 — §19.3 guard reads a record for the final artifact — 2026-10-16

- **`phaseCompare` persists an `EvaluationRecord` for the synthesized final.**
  `DecideWinner` (the §19.3 guard) consulted only the pre-synthesis proposal
  records, so the record backing the accept/reject decision never described the
  bytes being compared — and `ListByArtifact(previousID)` returned proposal
  records rather than one for the accepted artifact the next job compares
  against. The comparison phase now builds a record for the final artifact
  (verifier pass/score, `ComparedAgainst` = previous accepted) and consults it
  in the guard; it is persisted after the cost-aware max-score so
  proposal-based scoring is unchanged. Test:
  `internal/engine/multicandidate_test.go`.

### C4 — Gate G2 blind spots closed (M4, M5) — 2026-10-16

- **Route auth is parsed, not string-counted.** The "every internal API route is
  auth-wrapped" proof counted `mux.Handle(` occurrences, which missed
  `mux.HandleFunc` and wrapped sub-muxes. It now parses `handlers.go`'s AST,
  requires every `mux.Handle` route's handler to be `authMiddleware(...)`, and
  fails on any `mux.HandleFunc`.
- **The envelope-bypass proof derives its tool set from the closed set.**
  `toolenvelope.AllTools()` is now the source of truth; the gate fails if a
  closed-set tool is neither in the handler map nor explicitly unrouted (or if
  the map carries a stale row). `toolenvelope.ToolGitOperation` is the one
  explicitly unrouted entry (Git-as-undo is Core-side, ADR-0030). Tests:
  `internal/gate/gate_g2_test.go`, `internal/toolenvelope/allowlist_test.go`
  (`TestAllToolsMatchesIsKnown`).

### C3 — Reader Mode runs a scanner set (M3) — 2026-10-16

- **`gateway.ReaderOptions.Scanners` replaces `Heuristic`.** Fetched web content
  was guarded only by the ~10-regex prompt-injection heuristic. The Reader Mode
  pipeline now runs a scanner set worst-wins: the in-tree heuristic always, plus
  YARA (with the resolved in-tree rule set) and ClamAV when their binaries are
  installed (`cmd/athanor/gateway.go:newReaderScanners`). Unlike the ingress
  registry — which treats an absent external scanner as fail-closed `Uncertain`
  — an absent scanner here is omitted, so a host without ClamAV/YARA does not
  refuse every fetched page; any non-clean verdict still fails closed. Tests:
  `internal/gateway/reader_test.go` (`TestReader_RequiresScanners`,
  `TestReader_MultiScannerWorstWins`).

### C2 — ingress reads bounded before load — 2026-10-16

- **Pre-read size cap in `airlock/ingress`.** The watcher `io.ReadAll`'d an
  inbox file before the `size` scanner saw it, so a multi-GB drop was buffered
  into memory before being rejected. It now checks `Stat().Size()` against
  `airlock.max_ingress_bytes` (the same cap the scanner enforces) and rejects an
  oversize file without reading it, leaving the original in place and auditing
  the rejection. `ingress.Options` gained the required `MaxIngressBytes` field.

### C1 — egress export-tree validation wired — 2026-10-16

- **`airlock/egress.ValidateTree` is now called.** The package doc promised an
  export-tree path-containment walk, but nothing invoked it (dead code). The
  exporter now validates the written tree and fails the export closed — removing
  it and auditing `egress_blocked` — if any entry is a symlink escape, device,
  FIFO, or setuid/setgid node. Today's single-file export makes this a guard
  against a future multi-file export.

### B1 — goal lifecycle (status advances with the graph) — 2026-10-16

- **`project.Repo.RecomputeGoalStatus` + `GoalStatus`.** A decomposed goal's
  status was written once (`decomposed`) and never advanced, so every goal read
  as in-flight forever, `digest.GoalsCompleted` was always 0, and the boot
  reconcile re-walked stalled graphs on every start. The scheduler now
  recomputes the owning goal's status after each terminal callback, reconcile,
  and task reset: `completed` when every task is completed, `decomposed` while
  anything is in flight or a blocked leaf awaits an operator Reset, and
  `failed` once a task has terminally failed with nothing in flight.
  `NonTerminalGoalIDs` became `ReconcilableGoalIDs` (`pending`/`ready`/
  `running` tasks only), so a permanently-blocked goal is no longer re-walked
  at every boot. Tests: `internal/project/dag_test.go`
  (`TestRecomputeGoalStatus`), `internal/scheduler/orchestrator_test.go`
  (`TestGoalStatusAdvancesWithGraph`).

### M9 — bounded event-log scans (delta + batch) — 2026-10-16

- **`store.EventFilter.AfterID` + `store.LatestEventID`.** `QueryEvents` had no
  `id > lastID` delta, so the dashboard/watch SSE loops re-read the entire
  append-only `events` table every 500 ms per client, and the egress exporter
  re-scanned every job event every 5 s. The filter now supports a delta cursor
  and `LatestEventID` reads the tail (a `MAX(id)` index lookup); the two SSE
  loops seed from it and fetch only new events in 500-row batches, and the
  egress poll drains the log in 500-row batches until caught up. Tests:
  `internal/store/eventlog_test.go` (`TestQueryEventsAfterIDAndLatest`,
  `TestQueryEventsAfterIDDrainsInBatches`).

### H7 — atomic job + task-status scheduling write — 2026-10-16

- **`job.Repository.CreateTx` + `project.Repo.SetTaskStatusTx`.** `advance`
  inserted a `queued` job and *then* marked the task `running`; a failure
  between the two left the task `pending` with an orphan job that the next pass
  duplicated. The two writes now commit in one transaction (the scheduler opens
  it over the store), so a failed task-status compare-and-swap rolls the job
  insert back and the pass skips the task. Test:
  `internal/scheduler/orchestrator_test.go` (`TestAdvanceRollsBackOnStatusConflict`),
  `internal/project/task_state_test.go` (`TestSetTaskStatusTx`).

### H8 — operator task-reset seam (blocked DAGs are recoverable) — 2026-10-16

- **`Scheduler.Reset` + `POST /tasks/{id}/reset` + `athanor task reset -id ID`.**
  A task that exhausted its §7.2 retry/budget bound is set `blocked` and its
  dependents are blocked with it, but nothing ever moved it back — a stalled DAG
  needed manual database edits. Reset returns the blocked task and its
  transitively blocked dependents to `pending`, and pins `retry_baseline`
  (migration 0026) so `handleFailure` counts attempts from the reset point and
  grants a fresh retry window rather than re-blocking on the very next failure.
  A task that is not `blocked` is refused (409); dependents that still depend on
  another failed/blocked task are re-blocked by the following scheduling pass.
  Tests: `internal/scheduler/orchestrator_test.go` (unblock, fresh window,
  refusal), `internal/project/task_state_test.go` (`ResetTask`).

### Hardening sweep (2026-10-16)

- **Deep review of every subsystem** (design + implementation); high/medium
  findings fixed in commits `7bf9ca7`..`9c65b3b`, the rest recorded in
  [docs/known-issues.md](docs/known-issues.md) "Open (2026-10-16 review)" and
  the design-level deferrals in [ROADMAP.md](ROADMAP.md) §7.
- **Acceptance & state machine.** The comparison verifier now runs on the full
  hash-verified artifact (was the 4 KB judge head, falsely rejecting code
  artifacts >4 KB); added the missing `paused → comparing` resume edge.
- **Reflection loop (the dialectical retry was inert).** The reflector's
  proposal is now persisted and injected into the next divergence pass, and
  `max_reflection_loops=N` yields N full retries (was N reflections but N−1
  re-divergences).
- **Safety.** A routine network denial no longer freezes the daemon (security
  alarms are now alert-level; only self-modification/drift stay critical); the
  UI page title is escaped template data (was an XSS/template-injection vector);
  MCE `Owns` no longer leaks chunks across jobs; the structural gates now also
  forbid `os.StartProcess`, `golang.org/x/sys/unix`, and raw `net.Dial` family
  outside the gateway/loopback sites.
- **Autonomy/ops.** `require_ac_for_deep_work` is honored (was dead); a stale
  terminal callback is ignored by the scheduler (was double-counting retries);
  row+audit writes are atomic across job/project/artifact; `SetTaskStatus` and
  artifact status gained CAS guards; HITL escalation requests carry a TTL and a
  boot reconcile re-applies decided-but-unapplied outcomes; feedback review
  respects muted/expired global corrections; strategy `Mine` dedups cohort
  membership.
- **I/O robustness.** Research fetches are bounded by the diverging-phase
  budget; `llm.Stream` fails loud on a truncated/aborted stream; the evaluation
  audit event uses `json.Marshal` (not `fmt.Sprintf %q`); migration 0025 adds
  indexes on `events(project_id)` and `artifacts(job_id, kind)`.

### M9-T2b-2 — routing variance guard + `>=` structure recognition

- **`onboard.Route` MinSamples guard.** A candidate measurement below
  `RoutingOptions.MinSamples` is reported but never replaces the configured
  model — the M9 soak passed 6/6 then 0/2 on the same tasks, so a single-pass
  pass@k is too noisy to drive a swap.
- **`internal/verify` structure parser.** Now recognizes the `>= N x` (and the
  `≥` glyph) min-items phrasing — the bench acceptance criteria use
  `>= 3 concrete alternatives`, which the parser previously missed.

### M9 soak — data run findings (2026-10-16)

- **M9 soak.** A data-gathering soak; findings in
  [docs/soak-m9-findings.md](docs/soak-m9-findings.md). Pass 1 (`gemma4:12b-mlx`,
  `full` arm): **all six code tasks accepted**, 60% deterministic pass rate (the
  failures are non-code structural checks). Pass 2 was partial and failed 2 code
  tasks — **variance**: the same model passed 6/6 then 0/2, so single-pass pass@k
  on H-tier code is noisy. `kill -9` recovery was clean (~8 s); M9-T4b's
  evidence-based raise fired (candidates 3 → 10); no guidance was injected.

### M9-T4b — the hard-task raise keys on evidence, not just the hint

- **M9-T4b.** Following the M9-T2b smoke (a weak planner labelled every H-tier
  code task "easy"), the candidate raise now also fires on **evidence**: a task
  class with at least `HardByEvidenceMinSamples` recorded outcomes and an accept
  rate below `HardByEvidenceMaxAcceptRate` (0.5) is treated as hard, and
  `Adaptive` will not narrow it. This closes the gap where the one hard-task
  lever was gated on a signal a weak planner gets wrong.

### M9-T2b — qualification smoke (findings + routing)

- **M9-T2b (smoke).** A pre-qualification pass; findings in
  [docs/qualification-smoke-m9.md](docs/qualification-smoke-m9.md). **Judge:**
  `granite4.2:3b` is the best local judge (Spearman 0.81, cross-family);
  `gemma4:e4b` (0.48) is below the floor. **Generator:** on the H-tier code
  suite `gemma4:12b-mlx` passed 4/5 vs `ornith-1.5:9b`'s 2/6 — a ~2.4×
  generator. **Routing (`onboard.Route`):** `main` → `gemma4:12b-mlx`,
  `security` → `granite4.2:3b` (the cross-family rule excludes the gemma judge).
  The smoke also surfaced the difficulty-hint gap (fixed in M9-T4b) and the
  `OLLAMA_MAX_LOADED_MODELS=1` operator precondition.

### M9-T8 (part) — Core Pod deploy guide

- **M9-T8 (part).** [`docs/deploy-core-pod.md`](docs/deploy-core-pod.md): build
  (`make core-image`), the multi-arch manifest, the container config
  (`ollama_url: host.containers.internal`), the `podman run` invocation with the
  Podman socket and state/workspace volumes, platform notes (the Linux socket
  path; the macOS VM-crossing volume caveat), and the verification + security
  boundary. The fresh-install demo on Linux and macOS remains a human checkpoint.

### M9-T2b-1 — routing decision layer

- **M9-T2b-1.** `internal/onboard.Route` turns per-role measurements (a
  generator's deterministic pass rate; a judge's anchor agreement) into a routing
  proposal: per role, keep the configured model or recommend the best measured
  one above `MinImprovement`, with the judge role's cross-family rule enforced
  (a same-family or unknown-family judge is never recommended). Advisory only —
  the proposal is for HITL approval and never mutates config ([ADR-0049](docs/adr/0049-model-onboarding-qualification.md)).
  The measurement runs (generator pass@k; judge anchor agreement via
  `make probe-anchor`) remain the T2b-2 work.

### Fix — per-job `system_state` scratch is cleared at terminal

- The planner difficulty hint, the reflection and self-refine counters, and the
  §10.5 suppression row are per-job scratch; a finished job now clears all of
  them, so `system_state` no longer grows one set per job. Only the suppression
  row was cleared before, and M9-T1b's default-on refinement widened the gap.

### Fix — Core Pod image details

- `deploy/core.Containerfile` uses `/usr/bin/tini` (Debian's path; the Debian
  `tini` package installs `/usr/bin/tini`, not `/usr/sbin/tini`). Added
  `.containerignore` so the Core image build context excludes VCS metadata, the
  compiled binary, runtime state, and the probe/soak result trees (SQLite
  databases).

### M9-T7 — packaging-aware doctor

- **M9-T7.** `athanor doctor` reports the deployment shape (host binary vs Core
  Pod, detected via `/run/.containerenv` / `/.dockerenv`) and warns when
  `inference.ollama_url` does not match it — a Core Pod pointed at `127.0.0.1`,
  or a host binary pointed at `host.containers.internal` (ADR-0069 §3). The
  detection is an optional `Probes` extension, so the doctor surface stays stable.

### M9-T5 — Core Pod OCI image

- **M9-T5.** `deploy/core.Containerfile` + `make core-image` build the **Core
  Pod** image ([ADR-0069](docs/adr/0069-core-pod-packaging.md)): a multi-stage
  build compiles the single `athanor` daemon (CGO + `sqlite_fts5`) into a
  `debian-slim` runtime with the Podman client and `tini`. At run time the Core
  holds the Podman socket (mounted) to spawn Job Pods and exposes the loopback
  UI on 7420; Job Pods never receive that mount. Multi-arch via a manifest
  (`linux/arm64` + `linux/amd64`, Apple Silicon first). `internal/deploy` asserts
  the artifact and the Makefile target.

### M9-T4 — harder tasks get more candidates

- **M9-T4.** A task the planner flags `DIFFICULTY: hard` now raises the
  divergence candidate count to `execution.max_hard_task_variations`
  (default 10) per §13.1 ("for hard tasks: up to 10"), instead of always running
  `divergence_candidates` (3). The divergence phase still re-clamps to the same
  ceiling, and `Adaptive` keeps the raise (it only lowers compute on easy tasks).
  Bounded re-rolls remain opt-in: the F4 probes measured diversity at 0.6–0.88,
  above the 0.30 floor, so enabling them by default would add cost for little
  benefit.

### M9-T2a — model onboarding inventory

- **M9-T2a.** `internal/onboard` maps the configured personas to the installed
  backend models and reports, per role, whether the configured model is present
  and which installed models fit as alternatives (largest-first). It is the
  inventory plumbing for [ADR-0049](docs/adr/0049-model-onboarding-qualification.md),
  not qualification: it narrows the field and never claims a model is best — that
  is M9-T2b's bounded qualification run (generator pass@k; judge agreement).

### M9-T3 — deterministic `data` verifier

- **M9-T3.** The `data` archetype gains a deterministic verification edge: a
  candidate is validated against a JSON Schema (`execution.data_schema`,
  operator-supplied) in `internal/verify`, so `data` acceptance is decided by a
  parser rather than the advisory LLM judge — the verifier-less archetype the F4
  closeout flagged (ADR-0063). A missing schema degrades to the judge; a
  violation is a hard fail. Settable via `athanor project create -data-schema`
  and `POST /projects` (`execution.data_schema`). `additionalProperties: false`
  is enforced even when no `properties` are declared.

### M9-T1 — repair-on-test-failure (capability)

- **M9-T1a.** The engine captures a failing test run's stderr (bounded tail) and
  feeds it to the self-refine repair and the reflection prompt, so a candidate is
  fixed from the *real* failure rather than a truncated reason. The judge never
  sees the output (it reads the short verifier reason only).
- **M9-T1b.** `execution.self_refine` now defaults **on** (bounded by
  `max_self_refine_loops`, default 1): a failed cycle repairs the best candidate
  and re-verifies it through the deterministic verifier (Gate G3 intact); set
  `self_refine: false` to disable.
- Milestone **M9 Productization (0.0.0)** opened: capability + Core Pod OCI
  image ([docs/0.0.0-plan.md](docs/0.0.0-plan.md)).

### 0.0.0-rc — technique-guidance loop, soak deadline, release scope (2026-10-15)

- **M8-T26b.** Synthesis no longer discards a verified candidate: it draws from
  the highest-scoring candidate that passed deterministic verification and, for
  `code`, falls back to that candidate's bytes if the rewrite fails the real
  tests (audited `synthesis_fallback_to_candidate`).
  [ADR-0068](docs/adr/0068-synthesis-keeps-passing-candidate.md). Found by the
  0.0.0 soak: code jobs failed with `winner: none` while passing candidates sat
  in the evaluation records.
- **M8-T26.** Technique mining over grounded trajectories: `strategy.Mine` now
  also groups outcomes by executed cognitive operation (a "technique") and emits
  winning/losing technique insights per archetype, anchored in a grounded
  (deterministic-verifier) verdict. Numbers are rendered from the data; no LLM.
- **M8-T27.** Advisory technique-guidance channel: `ActiveStatements` renders a
  technique insight as a prefer/avoid line grounded in its inline evidence,
  injected at the existing §11.2 position 14. Advisory only — the eligible
  operation set is never narrowed ([ADR-0067](docs/adr/0067-technique-guidance-loop.md)).
- **M8-T28.** Auto-activation of grounded winning techniques on the daydream
  Strategy Mining action and `POST /strategy/mine`, above a strict bar
  (`strategy_analysis.technique_min_accept_delta`), bounded by
  `max_active_insights`, reversible via mute (now durable against re-mining).
  Persona/candidate insights keep the HITL gate.
- **M8-T29.** Exploration blend: `policy.Explore` drops the learned persona bias
  on a deterministic per-job basis (epsilon on familiar classes, proportional on
  novel ones), gated by `novelty_reset` (keep/reset/auto) alongside the M8-T9
  reset.
- **M8-T30.** Guidance A/B in the probe: `m3-t7-probe compare -baseline <dir>`
  renders the per-tier deterministic pass-rate delta between a guidance-off and a
  guidance-on run.
- **M8-T31.** Soak deadline + instrumentation: `m3-t7-probe soak -until
  midnight|HH:MM|RFC3339` (persisted so a resume does not slide it); `/healthz`
  exports the live goroutine count and `soak.csv` samples it; the soak config
  compresses the time-triggered schedules.
- **ADR-0066** (0.0.0 scope + soak re-specification, coverage over wall-clock),
  **ADR-0067** (advisory technique-guidance loop, superseding M8-T8b-as-narrowing),
  and **[docs/m8-plan.md](docs/m8-plan.md)** (the finite 0.0.0 acceptance set).
- **fix(config).** Default `inference.ollama_url` is now `http://127.0.0.1:11434`
  — the shipped Core is a host binary, and `host.containers.internal` (the
  container→host alias) did not resolve on the host.
- **docs.** Living docs de-MVP'd (`SECURITY.md`, `ROADMAP.md`,
  `docs/sqlite-setup.md`); M7/M8 status and the soak runbook updated.

### M8-T19 — repo-backed task: exercise the MCE working set

- A bench task can declare `repo:`; the probe copies it to a throwaway dir (so
  the fixture is never mutated), sets the project's `repository_path`, and runs
  an index pass before submitting the goal. The generated probe config enables
  `context_engine.seed_active_chunk` so the top-ranked repository chunk enters
  the full-fidelity working set (tier 3) — the MCE actually giving the model its
  repository. `code-refactor-provided` is the first repo-backed task.

### M8-T17/T14 — non-code source material, injection for all archetypes, JSON-schema check

- **Source material (T17/T19).** Authored the corpus's missing non-code inputs
  and wired `fixture:` in `tasks.yaml`: `doc-api-readme` (a module),
  `doc-cited-brief` (a sectioned source), `text-level-rewrite` (a passage),
  `doc-design-adr` (a problem), `doc-changelog-categorize` (raw changes),
  `adversarial-ambiguous-spec` (an inconsistent requirement), and
  `data-json-normalize` (events + schema). Those tasks are now answerable.
- **Injection (engine).** See below — all archetypes receive their material.
- **Validation (T14).** The probe gains a minimal JSON-schema validator
  (`json_schema` is now a **gating** check) and a `must_contain` deterministic
  check; `max_words` added to the rewrite and cited-brief tasks.

### Fix — task source material is injected for all archetypes, not just code

- The fixture/source tree a task provides was only shown to the model for the
  `code` archetype (`diverge.go`), so `document`/`text`/`data` tasks that
  require provided material (a long source to summarize, a passage to rewrite,
  an event list to normalize) received only the goal and criteria. The material
  is now injected for every archetype, with an archetype-appropriate header
  (`renderFixture`). This is the benchmark feeding the MCE's intended context.

### Fix — eval-verdict truncation on long test commands + arm-agnostic probe report

- The code verifier echoed the **full** test command into its failure reason,
  which the evaluation prompt passed to the judge; a long multi-line command
  made the judge echo it and truncate its own JSON (`parsing security verdict:
  unterminated JSON object`, seen in the M8 soak). The reason now carries a
  one-line, 120-char excerpt (`internal/verify.shortCommand`).
- The probe report keyed its headline / diversity / stability tables on the
  hard-coded arm names `dialectical`/`single`, so the soak's `full` and the
  ablation arms showed zeros. The report is now **arm-agnostic**: scores per
  (model, goal, arm), diversity per (model, arm), stability per
  (model, goal, arm).

### Fix — a hanging pod tool call stalled a job forever (found by the soak)

- The per-phase wall-time budget was applied **only to LLM calls**
  (`phases.go`), never to the pod tool calls (`execute_code` / `run_tests` /
  `lint`). A candidate whose test hung (an infinite loop, or a test blocked on
  stdin) left the job in `evaluating` indefinitely — the first 4h soak wedged on
  its very first task. Pod tool calls are now bounded by the evaluating phase
  budget (`Engine.toolContext`), and a tool timeout **soft-fails the candidate**
  (`tool_deadline_exceeded`) rather than failing the job, so the loop keeps
  moving. Regression test `TestToolDeadlineDoesNotHangJob`.

### Fix — Job Pod name mismatch broke every code exec (regression from `d0d884a`)

- `Start` names the container `athanor-job-<id>` (so `Sweep` matches), but
  `Exec`, `Stop`, and `supervise` still addressed the **bare** `<id>`. Every
  `podman exec` therefore returned **125** ("no such container"), so real code
  never ran, and `Stop` never removed the pod (orphans after every code job).
  A single `podName(id)` helper now names the container everywhere. Found by
  the M8 probe smoke; regression tests in `internal/jobpod`.
- The probe's post-arm orphan check now **settles** (polls up to 15s) before
  reporting: a terminal job's `stopPod` can lag the terminal transition the
  probe observes, so an immediate check raced the teardown and reported a
  transient non-orphan.
- `code-parse-duration` in the bench corpus still pointed at a non-existent
  fixture and used `python -m pytest -q`; it now uses the pinned `solution.py`
  contract with a self-contained hidden test, like the other five code tasks.
  Its dangling `fixture:` made the engine hard-fail at evaluation (ADR-0065 §6
  fails loudly on a missing fixture).

### M8-T25 — real-world-internal workflow map

- **M8-T25.** [docs/m8-workflows.md](docs/m8-workflows.md) maps the end-to-end
  workflows 0.0.0 must perform (code single/multi-file, document/text/data,
  allowlisted research, brainstorm, daydream, digest, HITL, power) to their
  evidence, and states how much the M8-T23 soak exercises versus what stays
  demo/unit — with the external/irreversible scope explicitly excluded.

### M8-T24 — process & recovery matrix

- **M8-T24.** [docs/m8-process-matrix.md](docs/m8-process-matrix.md) consolidates
  the failure/process scenarios 0.0.0 must survive (crash per phase, migration
  idempotency, backup→restore, kill switch, HITL expiry, orphan sweep, power
  transitions, `kill -9`, sleep/wake, 24h soak) with the test or harness that
  proves each, and marks the human checkpoints. Linked from the Gate G7
  checklist.

### M8-T23 — combined endurance + quality soak harness

- **M8-T23.** The probe gains `soak`: one long-lived daemon over the corpus,
  resumable (`metrics.jsonl` is append-only), early-stoppable (SIGINT finalizes
  with results so far), and incrementally reported (a rolling report after every
  pass). `-kill-after` injects one `kill -9` + restart and records it in
  `soak-events.log`. The sleep/wake checkpoint stays human. See
  [docs/soak-m7.md](docs/soak-m7.md).
- `soak -only <names>` / `-goals N` select a subset of the goal set for smoke
  and partial runs (same semantics as `run`).
- `soak -judge-model <tag>` overrides `personas.security.model` so the deciding
  judge is a different family from the generator (F4 cross-family guard).

### M8-T21 — corpus-aware probe report

- **M8-T21.** Each job row now carries its bench tier (`E`/`M`/`H`) and the
  deterministic non-code check outcome (passed/failed kinds, advisory kinds).
  The report gains a **tier × arm deterministic pass-rate** section: non-code
  tasks use their checks; code tasks use the engine's accept. This is the read
  that answers "does the loop help, and where".

### M8-T22 — component ablation arms in the probe

- **M8-T22.** `run -ablation` selects four arms isolating the loop's
  components — `single` (N=1, no reflection), `bestof3` (N=3, no reflection),
  `reflect` (N=1, reflection on), `full` (N=3, reflection on, optional
  self-refine) — instead of the dialectical-vs-single pair. An arm now carries
  `max_reflection_loops` / `self_refine`, rendered into the generated config.

### M8-T18 — non-code check engine in the probe

- **M8-T18.** `tools/bench/checks.go` turns a corpus task's `checks:`
  map into deterministic pass/fail (`required_sections`, `strict_section_order`,
  `exact_paragraphs`, `max_words`, `forbidden_phrases`, `no_headings`,
  bullet-count minimums). Semantic kinds (`json_schema`, fabrication,
  contradiction) are reported **advisory** and never gate. The corpus loader
  now carries `checks`.

### M8-T17 design — multi-file code artifacts and fixture staging (ADR-0065)

- **M8-T17 (design).** [ADR-0065](docs/adr/0065-multi-file-code-artifacts.md):
  a code candidate is a file **tree** stored as one blob; the pod stages a
  `Files` tree (sanitized relative paths) and overlays it on a task **fixture**,
  then runs the test command; git-as-undo commits the tree. Split into B1–B6;
  this makes the harder corpus's multi-file code tasks runnable.
- **B1.** `toolenvelope` gains a `File` type, `SanitizeRelPath`,
  `EncodeFiles`/`DecodeFiles`, and `IsTreeManifest`.
- **B2.** `execute_code` stages a `Files` tree into the pod scratch as a JSON
  manifest on stdin (never argv), re-validated in-pod; single-file `Code`
  remains the shorthand.
- **B3.** The engine parses `=== FILE: path ===` blocks into a candidate tree
  (`candidateFiles`); a lone `solution.py` keeps the write-and-run shorthand.
  The code prompt documents the multi-file marker convention; path traversal
  in a marker is rejected.
- **B4.** A dedicated `execution.fixture_path` (project execution config, no
  migration — the column is free-form JSON). The engine reads the fixture tree
  through a containment-safe reader (no symlinks, VCS/dep dirs skipped, size
  bounds), shows it to the model, and overlays the candidate on it for the test
  run. Distinct from `repository_path` (the evolving git-as-undo target).
- **B5.** Git-as-undo gains `CommitTree`: a multi-file candidate commits its
  files at repository-relative paths in one atomic commit; single-file and
  non-code artifacts keep the managed-namespace blob commit.
- **B6.** The six code tasks are revised to a pinned `solution.py`/package
  contract with self-contained hidden tests (bank/lru/expr verified against
  reference solutions). `code-bank-multifile` becomes the single-module
  `code-bank-atomic`; `code-refactor-provided` ships a `messy.py` fixture the
  model must refactor and extend. Single-file tasks need no fixture.

### M8-T16 — bench corpus loader in the probe

- **M8-T16.** The M3-T7 probe gains `-corpus eval/bench/tasks.yaml`: it loads
  the harder benchmark (ADR-0061) into the probe's goal shape so `run`,
  `judge`, and `report` operate on the M/H tasks instead of the locked E set.
  Fixtures, per-task check implementations, and anchor pairs are the
  remaining enabling work (M8-T17..T20).

### M8-T12 — adversarial self-critique and tree search (deferred, documented)

- **M8-T12.** Both operations are recorded as **deferred with rationale**, not
  implemented: neither can be shipped without a verification edge (a claimed
  break must be verifiable; tree search needs the harder corpus to be
  measurable). Documented in
  [docs/cognitive-operations.md §7](docs/cognitive-operations.md) under the
  ADR-0064 rule "no operation without a verification edge." The repertoire is
  not pruned; the operations are simply not invoked yet.

### M8-T11 — self-refine operation

- **M8-T11.** A new `refine` cognitive operation: when an evaluation cycle
  yields no passing candidate, the best-scoring candidate is critiqued and
  rewritten in place under a dedicated `refining` phase, then re-verified by
  the ordinary deterministic verifier — the operation's verification edge.
  Unlike reflection (prose proposal + re-diverge the whole set), self-refine
  repairs one candidate and re-evaluates only the repair. Opt-in
  (`execution.self_refine`, default false) and bounded by
  `execution.max_self_refine_loops` (default 1). The `llm` refiner call is
  attributed to `refine` in the trajectory; the re-verification to `verify`.
  [ADR-0064](docs/adr/0064-cognitive-operations.md),
  [catalog](docs/cognitive-operations.md).

### M8-T10 — exploration floor

- **M8-T10.** `strategy.OperationSamples` counts recent per-operation runs for
  a class, and `policy.ensureExploration` is the anti-collapse guard: a learned
  selection may drop a *proven* operation but never an unproven one (fewer than
  `ExplorationFloorSamples` recorded runs). The engine reads the counts through
  an optional `StrategyOperationHistory` seam. Selection still returns the
  baseline (M8-T8), so this is the guard placed before the narrowing lands.

### M8-T9 — novelty detection and the anti-rut reset

- **M8-T9.** `policy.Novelty` scores how far a task class is from history in
  [0,1] (pure; sample-count only, no embeddings). The engine's anti-rut reset
  (`execution.policy.novelty_reset: auto|reset|keep`, default `auto`) drops
  the learned persona bias on a novel class so specialisation never steers a
  genuinely new problem; the reset is audited as `novelty_reset`.
  [ADR-0064](docs/adr/0064-cognitive-operations.md).

### M8-T8 — operation-selection seam + shared vocabulary package

- **M8-T8.** The canonical cognitive-operation vocabulary and `Operation` type
  move to the leaf package `internal/cognitive`, imported by both `policy`
  (selection) and `strategy` (capture) — one source of truth, and the policy
  seam stays free of the store dependency. `policy.Plan` gains an `Operations`
  eligible-set surface: `Default` returns the baseline set (minus reflection
  when its budget is zero) and `Adaptive` narrows it on easy tasks; the
  decision is audited as `compute_planned.operations`. Execution does not yet
  vary with it (M8-T8b, once the harder corpus can justify a selection).

### M8-T7 — strategy trajectory (executed cognitive operations)

- **M8-T7.** Every terminal job now records its executed cognitive trajectory:
  migration 0024 adds `strategy_outcomes.operations_json`, holding the ordered
  operations (plan / diverge / verify / reflect / synthesize / compare /
  research / commit) with attributed calls and tokens, and grounded verdicts
  where a deterministic verifier decided. `internal/strategy` gains the
  `Operation` type and the canonical vocabulary; the engine derives the
  trajectory from the event log.
  [ADR-0064](docs/adr/0064-cognitive-operations.md),
  [catalog](docs/cognitive-operations.md).

### M8-T6 — Cognitive Operations design (ADR-0064)

- **M8-T6.** [ADR-0064](docs/adr/0064-cognitive-operations.md) and
  [docs/cognitive-operations.md](docs/cognitive-operations.md) fix the model: a
  shipped **repertoire** of cognitive operations, each with a verification
  edge, termination condition, and containment class (cognitive regulation);
  **selection** learned from grounded outcomes, calibrated by human evals,
  with the judge advisory; and a **novelty reset** toward the built-in default
  heuristics blended with exploration randomness. This is the spine for M8's
  ablation and learning substrate.

### M8-T4 — documented deliberate trust boundaries

- **M8-T4.** `SECURITY.md` records the intentional boundaries a reader might
  mistake for gaps: pod-supplied `run_tests`/`lint` commands execute inside
  the pod; the cross-site guard allows non-browser clients; the internal API
  distinguishes an envelope `403` from a gateway-policy `451`. The
  known-issues log now reads "Open: none" (O1/O2 fixed in M8-T1/T2).

### M8-T3 — scope-isolation structural gate

- **M8-T3.** `internal/gate/gate_scope_test.go` parses the shared wire types
  and fails the build when a scope-carrying `*Request` type (`Scope` /
  `ProjectID` / `JobID`) is not registered with the handler that constrains
  its scope server-side — so a future scope-trusting field cannot land
  silently. Enforces the security-review rule "no pod-supplied identifier
  may select a scope."

### M8-T2 — job context route resolves the real job (O2 + F-3)

- **M8-T2.** `GET /internal/v1/jobs/{id}` resolves a *job* to its task
  through `Repo.JobTask` and returns the job's real state; previously it
  loaded a task by a job id (a production 404) and hardcoded `"running"`
  (known-issues O2, security-review F-3). The handler harness now seeds a
  real job row (`seedProjectJob`).

### M8-T1 — gateway policy denial is distinguishable (O1)

- **M8-T1.** A gateway policy denial now returns `451` plus a new
  `toolenvelope.ErrPolicyDenied` (was a bare `403` folded into
  `ErrToolDisallowed`); the runner maps the two statuses to distinct
  sentinels and the engine audits `outcome=denied` separately
  (known-issues O1). Contract: [ADR-0019](docs/adr/0019-gateway-tools.md);
  tests: `internalapi/gateway_tools_test.go`,
  `runner/httpclient_test.go`, `engine/research_test.go`.

### F4 closeout + M8 (ADR-0063)

- **F4 closed — inconclusive.** The deterministic-verifier arm is met
  (42/42 code accepts decided without the LLM judge); the judge-trust and
  human-anchor arms are instrument-limited (saturated M3-T7 set, provisional
  anchor) and move to **M8 — Integrated Validation & Cognitive Regulation**
  (Gate G8). The repertoire of cognitive operations ships whole; selection
  is learned from grounded outcomes, and a novelty reset returns prior
  specialization toward the built-in default heuristics blended with
  exploration randomness. [ADR-0063](docs/adr/0063-f4-closeout.md).

### Verifier-first acceptance (ADR-0062)

- **`execution.policy.judge_mode` now defaults to `verifier`.** Deterministic
  verifiers decide acceptance where they apply; the LLM judge is an advisory
  tiebreaker, consulted only when no hard verifier is decisive and still bound
  by cross-family, quorum, and the §19.3 guard. `judge_mode: llm` restores the
  LLM-decided comparison. This formalizes the 10-model probe result — 42/42
  code accepts were decided deterministically while the judge was reliable but
  undiscriminating (saturated confidence, 40% verdict stability, 0.45–0.99
  scale variance). `data`/`media` remain judge-advisory (a recorded follow-up).
  [ADR-0062](docs/adr/0062-verifier-first-acceptance.md).

### G-F4 probe (2026-10-06)

- **10-model probe.** All ten models (3–35 B, five families) run as generators
  and as judges; findings in
  [docs/probes/gf4-closeout.md](docs/probes/gf4-closeout.md). Verifier arm met
  (**42/42 code accepts decided deterministically**); anchor agreement
  0.57–0.81 (8/10 ≥ 0.60); confidence still saturated; T-c only 40% 3-same;
  the dialectical loop shows no advantage on bounded code and mixed gains on
  text/document. Gate G-F4 **remains not fully closed** (human anchor rating
  pending; judge discrimination weak).
- **Probe harness fixes.** Judge-outer packet scoring (`49c3efa`), progress
  output (`3431296`), and `judge -think/-num-ctx/-max-predict` so the judge
  pass disables thinking and caps output consistently with the engine
  (`4728bf4`).
- **Agent (frontier) anchor rating.** *DeepSeek V4.1 Flash in OpenCode* rated
  the 16-case anchor ([report](eval/anchor/agent-rating-deepseek-v4.1-flash.md)):
  Spearman **0.984** vs the existing ratings (code cases 1.000), 15/16
  identical — far above the local judges' 0.57–0.81. Recorded separately from
  `ratings.csv`; a machine cross-check, not the human anchor.
- **Harder benchmark corpus** ([ADR-0061](docs/adr/0061-harder-benchmark.md),
  [spec](eval/bench/README.md)). `eval/bench/` specifies 15
  deterministic-first tasks in tiers M/H (the M3-T7 set remains the E
  baseline) across code, document, text, and
  data, plus an adversarial case and per-task anchor pairs — because the
  M3-T7 set saturated in the 10-model probe. The corpus is the specification;
  fixtures, test suites, and anchor pairs are the enabling work.

### Fixes (2026-10-06 review)

- **Containment and lifecycle hardening.** A static review of `internal/` and
  `cmd/` found and fixed: Job Pods were named by bare UUID so `Sweep` (the
  kill -9 orphan backstop) never matched them; `Stop` did not cancel the
  supervisor goroutine, which then spun on a failing `podman inspect` forever;
  `Start`'s duplicate-ID check was racy; `airlock/paths.Validate` checked
  symlink escape only at the final component, so a symlinked *directory* under
  root escaped; log rotation could permanently kill logging after a transient
  FS error; the gateway per-host rate-limiter map grew without bound; a failed
  scheduled backup re-fired within the same minute; the engine left a §10.5
  suppression row behind on the failure path; and the probe config let an
  out-of-matrix judge inherit the generator's family. Open items are recorded
  in [docs/known-issues.md](docs/known-issues.md).

### F5 — Hardening & Completion

- **F5-A (security).** Cross-site request defense ([ADR-0057](docs/adr/0057-cross-site-request-defense.md)).
  The loopback HTTP surface's Host-header allowlist (ADR-0011) closes DNS
  rebinding but not CSRF: a page the user visits can send a bodyless
  `POST /freeze` or a UI form post with the legitimate `Host`. A new
  `crossSiteMiddleware` in `internal/server` rejects state-changing requests
  (`POST/PUT/PATCH/DELETE`) unless `Sec-Fetch-Site` is `same-origin`/`none`,
  the request carries no browser signals at all (the CLI, Job Pods, curl), or
  `Origin` is one of the daemon's own origins. The origin set derives from
  the existing host allowlist, so there is no new config key; safe methods are
  untouched. Tests: `internal/server/cross_site_test.go`.

- **F5-C (config/engine).** Code acceptance gates ([ADR-0058](docs/adr/0058-verification-gates.md)).
  `require_tests_for_code` and `require_documentation_for_code` are now real,
  decisive gates (default true): a code candidate cannot pass unless its test
  command ran and passed, or it carries a recognized documentation construct
  (docstring, doc-comment block, or docs section). `compare_before_accept` is
  removed — it could only ever disable the §8.2 mandatory comparison, which
  Gate G3 forbids. Config parsing is strict, so a pre-F5 config that sets
  `compare_before_accept` now fails loudly at load. Tests:
  `internal/verify/docs_test.go`, `internal/engine/verification_gates_test.go`.

- **F5-B (MCE).** Automatic working set ([ADR-0059](docs/adr/0059-automatic-working-set.md),
  superseding ADR-0048 §T7c). The Dormant Index (§10.5 tier 6) now unions the
  job's own chunks with ranked, bounded project-repository chunks:
  `ChunkStore.IndexForProject` ranks `project_id = ? AND job_id IS NULL` rows
  by FTS5 `bm25` over the summary index (no model call), the engine passes a
  query hint from the task plus `context_engine.repository_index_limit`
  (default 20), and the adapter de-duplicates job-first. repository context
  now reaches a normal job's prompt and is one `context_swap` away. Opt-in
  tier-3 seeding (`context_engine.seed_active_chunk`, default false) is
  byte-capped by `seed_active_max_bytes`. Tests:
  `internal/mce/index_project_test.go`, `cmd/athanor/context_provider_test.go`.

- **F5-D (coverage).** Per-package coverage floor for the security-critical
  packages: `scripts/cover-check.sh` / `make cover-check` pins conservative
  statement-coverage floors on `internal/airlock/paths`, `internal/gateway`,
  `internal/toolenvelope`, `internal/internalapi`, and `internal/mce/division`
  (the whole-tree `make cover` number can hide a regression in one weak
  package). A new `coverage` CI job runs it, pinned by `internal/ci`.

- **F5-E (engine).** Shutdown semantics ([ADR-0060](docs/adr/0060-shutdown-semantics.md)).
  Graceful shutdown is **abandon-and-recover**: `SIGINT`/`SIGTERM` does not
  drain in-flight phases (state is committed per transition; `Recover` resumes
  on the next boot), but it now stops active Job Pods immediately via
  `Engine.StopPods` rather than leaving them for the M2-T5 startup sweep.
  Test: `internal/engine/pod_lifecycle_test.go`.

- **F5-F (docs).** Documentation-drift sweep: README status now reads
  M0–M6 complete / M7 code-complete / F5 hardening, the stale "M4-T8 done"
  deferred line is gone, and the M5 working-set caveat is replaced with the
  F5 resolution; ARCHITECTURE §25 gains an honest implemented/deferred Status
  column; the stale `internal/engine` package comment (MCE "arrives in M5",
  sub-steps "in synthesizing") is corrected; and the deploy unit's repository
  URL casing matches the module path.

### F4 (probe pre-work)

- **Outcome capture + pod teardown ordering.** `engine.Run` now captures a
  job's `StrategyOutcome` **before** stopping its Job Pod, so an offline
  collector never observes a terminal job with no outcome row (the M3-T7
  code-goal capture gap). The failure path now also stops its pod instead of
  leaking it to the next boot's M2-T5 sweep. Pre-work for the G-F4 closeout
  probe ([plan](docs/probes/gf4-probe-plan.md)).

### M7 — Endurance & Release

- **M7-T9/T10.** Soak harness + release checklist. `scripts/soak.sh` /
  `make soak` repeat the quality-probe workload (RSS/DB/disk sampling,
  budgets) for `SOAK_HOURS`; the runbook is `docs/soak-m7.md`. Gate G7
  close-out, the §31.3 audit table, and the demo are in
  `docs/m7-gate-g7.md` and `docs/demo-m7.md`. The 24h run, fresh-install
  timing, and audit sign-off are human checkpoints.
- **M7-T7/T8.** Packaging + headless install. `deploy/jobpod.Containerfile`
  (Job Pod base image, `make jobpod-image`), `scripts/install.sh` (binary +
  `--service`), systemd user unit / launchd agent templates, and
  `athanor start` (doctor then serve). `internal/deploy` asserts the artifacts
  and Makefile targets. [ADR-0056](docs/adr/0056-packaging.md).
- **M7-T6.** Morning Digest (§27.2). `internal/digest.Build` aggregates a
  window's completed/failed jobs (with reasons), goals/tasks, artifacts by
  status, pending HITL, active alarms, daydream output, and token usage;
  `GET /digest?hours=N` and `athanor digest`. [ADR-0055](docs/adr/0055-morning-digest.md).
- **M7-T4.** Backups (§23.4). `internal/backup` adds a snapshot wrapper, a
  retention pruner, an atomic offline restore, a dependency-free 5-field cron
  matcher, and a scheduler that audits `backup_created`. CLI:
  `athanor backup`, `athanor restore -from <file> -force`. `store.Backup`
  no longer collides on same-second snapshots. [ADR-0054](docs/adr/0054-backups.md).
- **M7-T3.** Alarms (§22.3). `internal/alarms` adds the nine-category /
  four-level model, a persistent active/resolved store (migration 0023), a
  pure `Detect` covering every category, and a `StoreLoader`-backed monitor;
  a `critical` alarm freezes through the kill switch. Surfaces: `GET /alarms`,
  `POST /alarms/{id}/resolve`, `athanor alarms`. [ADR-0053](docs/adr/0053-alarms.md).
- **M7-T2.** Daydreaming engine (§17). `internal/daydream` owns the §17.1
  closed action set + `DaydreamLog` (migration 0022); the cmd driver adds
  Proactive Documentation (`main`, draft README), Feedback Review (security,
  global correction from repeated project rules — `SourceFeedbackReview`), and
  Strategy Mining (deterministic §13.4 aggregation → proposed insights).
  `skill_refinement` stays deferred; all actions are draft-only and
  battery-gated. [ADR-0052](docs/adr/0052-daydream-engine.md).
- **M7-T1.** Power/idle integration (§24). Pure `power.Decide` policy (AC,
  battery threshold + override, active hours, idle, sleep) with a
  `Supervisor` poll loop over an injected `Observer`; platform adapters in
  `cmd/athanor/power_{darwin,linux,other}.go` (`pmset`/`ioreg`/`caffeinate`;
  `/sys/class/power_supply`/`xprintidle`/`systemd-inhibit`), Gate-G1
  allowlisted. The engine gains a `PauseGate` (battery/sleep pause, distinct
  from the kill switch) and `ResumePaused` for wake/AC-restore.
  [ADR-0051](docs/adr/0051-power-supervisor.md).
- **M7-T5.** `athanor doctor` — host/backend/config diagnostics per §30.2.
  `internal/doctor` is a pure check engine over an injected `Probes` seam;
  `cmd/athanor/doctor.go` is the only OS-touching implementation (`os/exec`,
  HTTP, `/proc`, `sysctl`), allowlisted by Gate G1. Checks: rootless Podman,
  Git, Ollama reachability, per-persona model presence (with the literal
  `ollama pull` remediation), memory, disk, state-dir writability, Job Pod
  image, §12.6 context feasibility, network policy. Fail vs. warn severity
  is documented. [ADR-0050](docs/adr/0050-doctor.md).

### F4 — adaptive judgment & verification (code complete)

- **F4-T1.** `internal/policy` — a pure compute/model-selection seam
  (`Plan{Candidates, MaxReflectionLoops, JudgeMode, JudgeCount, ModelRouting,
  DivergenceRoles}`); the engine routes every phase through it and audits
  `compute_planned`. Default reproduces pre-F4 behavior.
  [ADR-0044](docs/adr/0044-compute-policy-seam.md).
- **F4-T2.** The planner emits a `DIFFICULTY:` hint; `strategy.RecentStats`
  supplies per-archetype outcome history; `execution.policy.compute_policy`
  selects `default`/`adaptive`.
- **F4-T3.** `internal/verify` deterministic verifiers (tests/lint/structure);
  `phaseCompare` is verification-first (a decisive verifier decides; the LLM
  judge only on ties, and only cross-family); per-persona `family` config.
  Per-candidate pod tests. [ADR-0045](docs/adr/0045-verification-first-selection.md).
- **F4-T4.** Judge quorum, the reward-hacking guard (a decisive verifier
  failure overrides an LLM `new`), and `internal/judge` Spearman anchor
  calibration. [ADR-0046](docs/adr/0046-judge-protocol.md).
- **F4-T5/T6.** Heterogeneous divergence personas with a bounded Jaccard
  re-roll; cost-aware tie acceptance with cost on the comparison audit.
  [ADR-0047](docs/adr/0047-diversity-and-cost.md).
- **F4-T7.** Active-insight persona-plan bias (`policy_biased_from_insight`),
  reflection gating on security failures, and the MCE working-set scope
  decision. [ADR-0048](docs/adr/0048-reduce-and-complete.md).
- **F4-T8.** Per-phase `think` (off for judgment), `max_output_tokens`, and
  per-call bounds audited on every `llm_call`.

### F4 follow-ups (2026-10-05)

- **A1** code fences are normalized at artifact persistence (diverge +
  synthesize), not only at pod execution.
- **D** single-model residency: ARCHITECTURE §12.5 states one resident model
  (cross-family roles swap), the probe verifies via `/api/ps`, and
  `inference.keep_alive` is forwarded and audited.
- **C0** the human anchor is expanded to 16 cases (harder text/document +
  objective code labels anchored by test pass/fail).
- **B** the probe gains `-judge-mode`/`-judge-model`/`-alt-model`; the report
  shows the deterministic-accept fraction and a cross-family guard.
- **C1** `anchor -protocol pointwise5|pointwise100|pairwise` and
  `internal/judge` `KendallTau`/`PairAgreement`; measured on the 16-case
  anchor (gemma 0.61, granite 0.53, self-judge 0.77; pairwise position-biased).
- [ADR-0049](docs/adr/0049-model-onboarding-qualification.md) (proposed) —
  model onboarding & qualification; backlog.
- [Verifier-run findings](docs/probes/f4-verifier-run.md).

### M3-T7 — quality probe (in progress)

- **M3-T7.1.** Structured-judgment determinism precursor
  ([ADR-0012](docs/adr/0012-llm-format-json.md) §Implementation status).
  `format: "json"` is now sent on the `evaluating`/`comparing` phases (the
  ADR-0012 D1 wire change was previously unimplemented), and an optional
  `inference.judgment_seed: derived` pins a seed derived from the
  job/phase/candidate bytes on Temperature-0 calls. The resolved format
  and seed are recorded in every `llm_call` audit row; `llm.Request`
  gains `Seed`/`Format`; divergence is never seeded. Tests:
  `internal/llm/TestChatForwardsSeedAndFormat`,
  `internal/engine/TestJudgmentSeed`, `internal/config/TestInference_*`.
- **M3-T7.0/.2/.3/.4.** Protocol + scaffold reconciliation; pure analytics
  (Jaccard diversity, calibration bins, stability classes); the
  self-managed probe runner (generated arm configs, blind judge packets,
  read-only outcome capture, `report.md`); real-loader validation of the
  generated configs and a boot pre-flight. Findings pending the live run
  ([protocol](docs/probes/m3-t7-quality-probe.md)).
- **M3-T7.5.** Judgment JSON robustness
  ([ADR-0042](docs/adr/0042-judgment-json-robustness.md)). The smoke run
  hard-failed 3 of 4 jobs because `format:"json"` guarantees parseable but
  not *typed* JSON. `llm.Request.Format` now carries a JSON schema per
  judgment phase, the verdict parser tolerates common type drift and audits
  every coercion (`verdict_coerced`), and the evaluation prompt pins
  `score`/`confidence` to 0.0–1.0 with defensive normalization.

### Fixes

- **fix(server): apply `network.external_api_host_allowlist` at boot** —
  ADR-0011's configurable Host-header allowlist was validated by the
  config layer but never wired into the server, so the daemon was pinned
  to the built-in default list and any non-default `-addr` answered 421.
  Found during the M3-T7 pre-flight. Defaults flow through unchanged;
  configured overrides now take effect.
- **fix(engine): first-artifact acceptance no longer requires
  `better_than_previous`**
  ([ADR-0043](docs/adr/0043-first-artifact-acceptance.md)). The §19.3 guard
  downgraded a fresh project's first artifact to `none` unless the judge set
  `better_than_previous=true` — a flag with no referent when no prior artifact
  exists, which real models set inconsistently. The M3-T7 smoke failed half its
  fresh-project jobs at 0.90–0.95 quality because of it. With no previous, a
  passing, confident record now backs `"new"`.
- **fix(llm): cap output tokens per call**
  (`inference.max_output_tokens`, default 4096) — the runaway guard. A
  degenerate generation (an unbounded string in the verdict JSON) could
  otherwise stream for the full HTTP client timeout; the M3-T7 smoke saw
  evaluating calls hang for ~10 minutes. Bounding generation turns a hang into
  a fast truncation the parser rejects.
- **fix(security): `context_swap` enforces scope ownership** — the route now
  forces the scope to the authenticated job (a client-supplied scope is
  ignored) and the Core rejects a target chunk that belongs to another job or
  project (`mce.ChunkStore.Owns`), closing a cross-scope read/active-pointer
  gap in the untrusted-pod tool surface. Found in the M3-T7 deep review of the
  MCE integration.
- **fix(llm): disable thinking by default** (`inference.think`, default false) —
  a thinking-capable model (`ornith-1.5:9b`) spent the entire output-token
  budget on its reasoning phase, leaving the visible content empty
  (`no JSON object in verdict: ""`) and failing the comparing phase.
  `think: false` makes the model answer directly; `true` re-enables reasoning.
- **M3-T7.6–.8.** Probe harness completed: self-managed runner, generated arm
  configs, blind judge packets, offline third-party judging (`gemma4:12b-mlx` +
  `granite4.2:3b`), run guards + soak sampling, `-only` micro selection, and a
  reflection-off baseline (`execution.max_reflection_loops: 0`, now explicitly
  disableable). [ADR-0044](docs/adr/0044-compute-policy-seam.md) records the
  F4-T1 compute-policy design. The bounded smoke validated the harness (4/4
  jobs) and surfaced the defects above; the full run's findings seed F4
  ([plan](docs/f4-plan.md), results skeleton
  [`docs/probes/m3-t7-quality-probe-results.md`](docs/probes/m3-t7-quality-probe-results.md)).

### M6 — Autonomy & Feedback

- **M6-T11.** Strategy analysis ([ADR-0041](docs/adr/0041-strategy-analysis.md)).
  `strategy.Mine` deterministically groups captured outcomes into cohorts by
  strategy feature (persona, candidate count) and applies §13.4's thresholds
  (cohort floor, accept-rate delta, directionally-consistent confidence),
  writing **proposed** insights whose statements are rendered from the numbers
  (no LLM in the detection path). Proposed insights are provably inert:
  `ActiveStatements` returns active insights only, and the engine injects them
  at §11.2 position 14 / tier 7 (audited `strategy_notes_injected`).
  Promotion is HITL-gated through the M6-T4 queue (`strategy_analysis.auto_promote`
  default off); muting is direct. Exposed by `GET /strategy/insights`,
  `POST /strategy/mine`, `.../promote`, `.../mute`, `athanor strategy ...`, and
  a read-only Statistics panel.

- **M6-T10.** Strategy capture ([ADR-0040](docs/adr/0040-strategy-capture.md)).
  Migration 0021 adds `strategy_profiles`, `strategy_outcomes`, and
  `strategy_insights`. `internal/strategy` records a StrategyProfile at job
  start — derived with **zero inference** from the engine's fixed phase →
  persona map, resolved temperatures, and candidate count — and an immutable
  StrategyOutcome at terminal state (result from the job state plus the
  comparison winner, score from EvaluationRecords, confidence/tokens from the
  event log, wall time from the job timestamps, reflection loops from the
  typed counter). `UNIQUE(job_id)` makes capture idempotent, and a boot
  `Backfill` creates records for legacy terminal jobs. `strategy_insights`
  is created but mined in M6-T11.

- **M6-T9.** Feedback-loop E2E. `internal/engine/feedback_e2e_test.go`
  (`TestFeedbackLoopE2E`) runs a job to a document artifact, records the
  §18.4 structured rejection through `corrections.Capture`, then runs a
  second job for the same project and asserts the derived rule and the
  `RELEVANT CORRECTIONS` section appear in its prompt, with a
  `corrections_injected` audit row naming the record. It also proves the
  correction did **not** leak into the first job's prompt.

- **M6-T8.** Local web UI ([ADR-0039](docs/adr/0039-local-web-ui.md)).
  `internal/ui` (stdlib `html/template` + SSE, mounted at `/ui` on the
  loopback listener) serves Dashboard (active/terminal jobs, pending HITL
  approvals with approve/reject/defer, freeze state; the phase cell updates
  within ~1s from `/ui/events`), Projects (artifact history with an LCS diff
  against the superseded version), Corrections (the mandatory §18.4 rejection
  form plus mute/edit/promote), and Watch (`/ui/jobs/{id}/stream` multiplexes
  streamed model tokens and job events; interruption notes; pause/resume/
  cancel/retry). `llm.Client.Stream` (Ollama NDJSON) and the engine's
  nil-safe `TokenSink` and `InterruptionStore` seams back it; migration 0020
  adds `interruption_notes`. Loopback-only, no new dependency.

- **M6-T7.** Feedback injection ([ADR-0038](docs/adr/0038-feedback-injection.md)).
  `corrections.Relevant` returns the active records that apply to a project
  (project-scoped plus global), ordered severity → scope → recency and capped;
  the engine's nil-safe `CorrectionSource` seam renders them into §11.2
  position 8 / §10.5 tier 4, so a high-severity project correction outranks
  everything lower and the ladder may still evict the tier last. Every call
  appends a `feedback` `corrections_injected` audit row (ids, count, tier
  tokens, suppressed flag) and increments `applied_count` for records that
  survived into the prompt. `PATCH /corrections/{id}` gained §18.3 edit
  fields. Vector-similarity ranking is deferred to the `Relevant` seam.

- **M6-T6.** CorrectionRecords ([ADR-0037](docs/adr/0037-correction-records.md)).
  Migration 0019 completes the §18.2 shape (`artifact_id`, `scope`,
  `user_feedback`). `internal/corrections` maps all nine §18.1 sources to a
  default category/severity/derived rule and enforces the §18.4 mandatory
  rejection form (category, severity, reason, desired behavior, scope) for
  user-driven sources; `Active` returns severity-ordered records for
  injection, and `ListByProject`/`SetStatus`/`MarkApplied` back the UI. The
  engine reports a phase failure as a `runtime_error` record through a
  nil-safe `CorrectionSink`, and every capture writes a `feedback` event.
  `POST`/`GET /projects/{id}/corrections`, `PATCH /corrections/{id}`, and
  `athanor reject` / `athanor corrections` expose it. All nine sources are
  covered by tests.

- **M6-T5.** HITL-gated `git_push` ([ADR-0036](docs/adr/0036-hitl-git-push.md)).
  A push attempt — `POST /projects/{id}/push` or `athanor push -project <id>`
  — only creates a `git_push` HITL request; nothing touches the remote until
  an operator approves it. `hitl.Service` gained a per-type `Approver` seam
  invoked only on approve, and the daemon registers one that runs
  `gitClient.Push` (the Gate-G1-allowlisted Git adapter, now with an
  injectable runner) and audits `git_pushed` / `git_push_failed`. A rejected
  or expired request never invokes it, so the remote is untouched. `git_push`
  stays out of the pod tool envelope: it is a Core action, not a pod tool.

- **M6-T4.** HITL request queue ([ADR-0035](docs/adr/0035-hitl-queue.md),
  [plan](docs/m6-plan.md)). Migration 0018 adds `jobs.awaiting_from`, so the
  §8.1 `awaiting_approval` state is now reachable and resumes to exactly the
  state it left (repository-enforced); the engine parks there instead of
  erroring. `internal/hitl` provides a repo (`Create`/`Get`/`Pending`/`List`/
  `Decide`/`ExpireOverdue`) and a service (`Await`/`Decide`/`Expire`): approve
  resumes and re-enqueues the job, reject and expiry fail it, defer keeps it
  pending with a later window. `GET /hitl`, `POST /hitl/{id}/decision`, and
  `athanor hitl list|approve|reject|defer` expose the queue; the scheduler's
  M6-T3 `Escalator` seam now creates `task_escalation` requests; and a daemon
  goroutine denies overdue requests on `hitl.expiry_interval`. The first
  job-linked caller is M6-T5's HITL-gated `git_push`.

- **M6-T3.** Task failure policy ([ADR-0034](docs/adr/0034-task-failure-policy.md),
  [plan](docs/m6-plan.md)). A failed task is retried up to
  `execution.max_task_retries` (default 2, explicit 0 disables; a task's own
  `budget.max_jobs` is a tighter bound), then moves to `blocked` — which the
  M6-T2 closure propagates to its descendants — and the policy attempts
  re-decomposition before escalating. The scheduler reports the cause
  (`retries_exhausted` vs `budget_exhausted`) in a `task_retry` /
  `task_redecomposed` / `task_escalated` audit row, and a cancelled job is
  terminal (no retry). The `ReDecomposer` and `Escalator` seams are nil-safe;
  the concrete alternative-persona adapter is T3b and the real HITL writer is
  M6-T4. §7.2 rows 1–3 each have an automated scenario.

- **M6-T2.** Dependency scheduler ([ADR-0033](docs/adr/0033-dependency-scheduler.md),
  [plan](docs/m6-plan.md)). Migration 0017 rebuilds `tasks` to the canonical
  §7.3 lifecycle and adds `task_type` (M1 `in_progress`/`done` rows are
  remapped; inbound FKs, the self-reference, and the index/trigger survive).
  `internal/scheduler` provides the pure `Leaves`/`Ready`/`Blocked` graph
  functions and a mutex-serialized orchestrator (`Start`, `OnJobTerminal`,
  `Reconcile`) that executes ready leaves in dependency order and, when a task
  fails, marks its descendants `blocked`. The engine gained a nil-safe
  `SetOnJobTerminal` seam (fired on the normal terminal branch and the
  phase-error path) and the daemon reconciles non-terminal goals at boot.
  `execution.dag_decomposition` (default **false**) gates decompose-then-
  schedule on `goal submit`, so the M1 single-task path is the default.

- **M6-T1.** DAG decomposition ([ADR-0032](docs/adr/0032-dag-decomposition.md),
  [plan](docs/m6-plan.md)). A new pure `internal/dag` package parses the
  model's structured output and validates it deterministically (unique keys,
  resolved parent/dependency references, acyclicity with a topological order,
  depth/node/leaf-coverage/budget bounds); `internal/decompose` makes the
  `tall`-persona call, retries a parse or validation failure once with `main`,
  and persists the accepted graph through the new `project.Repo.CreateDAG`
  (atomic, key→ID resolved) — no migration, because the existing `tasks`
  columns already carry the graph. Exposed as `POST /projects/{id}/decompose`,
  `GET /projects/{id}/tasks`, and `athanor goal decompose`; graph bounds are
  `execution.dag_max_tasks/depth/total_jobs`. `goal submit` is unchanged until
  the M6-T2 scheduler enqueues ready tasks.

### Foundations — F3: documentation, correctness & hardening sweep

- **F3-T6.** The M3-T7-b/c quality-measurement **runbook** lands in
  [docs/probes/m3-t7-quality-probe.md](docs/probes/m3-t7-quality-probe.md):
  the manual collection recipe (event-table queries, binning, the T=0
  stability approximation and its confound), with the honest note that the
  measurement is **pending a live model run** and no findings are fabricated.
  The execution stays a ROADMAP §7 backlog item.

- **F3-T4.** Per-project execution config ([ADR-0031](docs/adr/0031-project-execution-config.md)):
  migration 0016 adds `projects.execution_json`; `project.Execution`
  (`test_command`, `build_command`, `linters`) is settable via
  `athanor project create -test-command/-build-command` and the `execution`
  object on `POST /projects`; `phaseEvaluate` runs the project's resolved
  command instead of a hard-coded `pytest -q` (code projects default to
  `pytest -q`, so existing behavior is unchanged). The execute_code language
  set stays `python` — multi-language is a separate task.

- **F3-T5.** Git-as-undo lands ([ADR-0030](docs/adr/0030-git-as-undo.md)):
  migration 0015 adds `artifacts.git_commit`; accepting an artifact commits
  it to `.athanor/artifacts/<kind>/<id>` on an `athanor/<project>` branch via
  the Core-side `cmd/athanor/git_client.go` (the second Gate-G1-allowlisted
  `os/exec` file) and records the SHA. Best-effort: no repository, a dirty
  worktree, or a git failure is audited and non-fatal. Never pushes.

- **F3-T3.** [ADR-0029](docs/adr/0029-file-io-containment-scope.md) records
  the containment scope (externally-influenced paths route through
  `airlock/paths`; internal/operator-controlled paths are exempt), and the
  ingress watcher now opens inbox files through `OpenNoFollow` instead of
  validating and re-opening by path — closing the Lstat→open TOCTOU window
  on the one path class that is genuinely attacker-named.

- **F3-T7.** CI and test rigor: the `integration` job is now **required**
  (behavioral probes gate merges, pinned by `internal/ci/ci_test.go`); new
  fuzz targets cover `airlock/paths.Resolve` and the verdict brace scanner
  (`make fuzz`); a new `internal/docs` test fails the build on any broken
  relative Markdown link (it caught one on first run, in `docs/demo-m1.md`);
  and `make cover` reports a 69.2% statement baseline.

- **F3-T9.** Repository security posture: `SECURITY.md` (private
  disclosure), `.github/dependabot.yml` (gomod + actions), and a PR
  checklist template.

- **F3-T8 (partial).** The documentation contradiction sweep: `README.md`
  now lists the full 8-tool closed set (was 7, missing `query_memory`) and
  scopes the §21.3 containment claim to externally-influenced paths;
  `ARCHITECTURE.md` §2 drops unadopted stack entries (`gopsutil`, the Web UI)
  and the unimplemented `sqlite-vec`, and corrects the `fsnotify` attribution
  (airlock ingress, not the Host Adapter); `config.example.yaml` and the
  `internal/toolenvelope` package doc drop the "two tools" era; and a stale
  `phaseCompare` doc comment is removed from `internal/engine/phases.go`.
  Intentional present-tense descriptions are unchanged.

- **F3-T2.** Error and seam hygiene: the external API's manual-export route
  maps a missing artifact/project to 404 via `errors.Is` on the store
  sentinels (the old string compare used `"artifact: not found"`, which never
  matched the real `"artifact not found"`, so it returned 500); `Engine.New`
  installs an `openFreezer` fallback so the kill-switch seam is nil-safe like
  `staticCap`; and `internal/gate/gate_test.go` loses a duplicated `violations`
  block and an unused local.

- **F3-T1.** Toolchain enforcement: `.golangci.yml` makes the linter set
  explicit and turns on the `gofmt`/`goimports` formatter checks the v2
  default set omits (three drift sites, including `internal/mce/index.go`,
  were fixed); CI gains `vuln` (`govulncheck`) and `tidy` (`go mod tidy` +
  `git diff --exit-code`) jobs with matching `make vuln` / `make tidy-check`
  targets; `go.mod` is normalized. `internal/ci/ci_test.go` pins the jobs.

### M5 — Context Engine — M5-T8: repository indexing pipeline

- **M5-T8.** The MCE gains its producer. Ten commits (`M5-T8.1`–`M5-T8.10`)
  plus the doc sweep:
  [ADR-0028](docs/adr/0028-repository-indexing.md) + [plan](docs/m5-t8-plan.md)
  lock the design — a project `repository_path` ([§6.1](ARCHITECTURE.md)),
  an `indexed_sources` manifest (migration **0014**) for incrementality, a
  bounded pipeline (walk → divide → prune → summarize → embed), a
  path+summary+content **embedding digest**, referentially-safe pruning, and
  three triggers (CLI / API / idle). `projects.repository_path` is set by
  `athanor project create -repo`. `internal/mce` gains `index_walk.go`
  (`Discover`), `manifest.go`, `index.go` (`Indexer.RunOnce`/`RunAll`), and
  `prune.go` (`PruneSource`); it still imports no `internal/llm` — the
  summarizer and embedder are the existing seams whose adapters live in
  `cmd/`. `athanor index -project` and `POST /projects/{id}/index` run it to
  completion; the §17.1 Repository Exploration daydream action runs one
  bounded pass per project under the existing power/idle/freeze gates.
  Empirical proof: an unchanged repository makes **zero** model calls on a
  second pass; an edit/delete converges; a mid-size repo is reachable via
  `query_memory` → `context_swap` (`TestIndexRepositoryEndToEnd`). **M5 is
  complete; Gate G5 is fully closed.** Demo:
  [docs/demo-m5-t8.md](docs/demo-m5-t8.md). `make check` green throughout.

### Foundations — F2: SQLite single-connection discipline

- **F2.** [ADR-0027](docs/adr/0027-sqlite-single-connection.md) turns the
  ADR-0003 single-connection contract (`SetMaxOpenConns(1)`) into an enforced
  property rather than a comment a contributor has to have read. An audit found
  the invariant already holds — nine transactions, all DB-only, and no
  `db.Conn()` anywhere — so the work is enforcement, not repair: a new
  structural gate (`internal/gate/gate_tx_test.go`) fails the build when
  `BeginTx`/`Begin(` appears in `internal/engine` or `cmd/`, or when `Conn(` is
  taken outside `internal/store`; and a runtime guard
  (`internal/store/concurrency_guard_test.go`) pins the pool cap and proves a
  concurrent mixed workload returns the one connection (a leak deadlocks the
  pool and the test hangs instead of passing quietly). The gate is
  package-shaped, so a new transaction in a storage package is a non-event
  while one in the orchestration layer is a build break. Both were proven to
  fail on a deliberate violation, then reverted.

### M5 — Context Engine — M5-T7: `query_memory` (hybrid retrieval)

- **M5-T7.** §25's `query_memory` and §10.2's Semantic Relevance axis land in
  eight commits (`a6bc52a`–`60dec1a`):
  [ADR-0026](docs/adr/0026-memory-retrieval.md) + [plan](docs/m5-t7-plan.md)
  lock the decisions — FTS5 adopted project-wide via the `sqlite_fts5` build
  tag (with a `store.CheckFTS5` boot preflight that fails loudly, naming the
  tag, before any migration runs), and the vector half as a `VectorIndex` seam
  with an **in-Go cosine** implementation over BLOB embeddings. The native
  sqlite-vec `vec0` accelerator is deferred to T7b/M7 packaging — a recorded
  deviation from the task's wording: the task-000 connection-affinity
  constraint is honored by the single seam that owns it, not by loading the
  extension. Migration **0013** adds two external-content FTS5 tables (over
  `compacted_memory.content` and `dormant_index.summary`) with
  insert/update/delete sync triggers, plus `memory_embeddings`.
  `internal/mce/query.go` is the retrieval engine: FTS5 `bm25()` and cosine
  fused with **reciprocal rank fusion** (k=60), each hit carrying per-signal
  ranks and provenance, scope isolation mandatory (an empty scope returns
  nothing rather than every project's memory). `llm.Client.Embed` speaks
  Ollama `/api/embed`. `query_memory` joins the §25 closed set (**7 → 8**),
  Core-executed behind the auth middleware and the per-job envelope, with Gate
  G2's envelope-bypass check now targeting *handler declarations* rather than
  the first file mentioning a tool name (the old search was
  alphabetical-order-dependent). The `cmd/athanor` adapter and boot wiring make
  the route live; the vector half stays inert until
  `context_engine.memory_embedding_model` is set (the `search_web`-inert
  pattern). Demo: [docs/demo-m5-t7.md](docs/demo-m5-t7.md). `make check` green
  throughout.

### CI — behavioral probes now run in CI (F1)

- **CI integration job.** `make test-integration` now covers both probe
  packages (`./internal/jobpod/...` **and** `./internal/gateway/...`), so
  the M4-T8 gateway probes are no longer orphaned, and a new
  `integration-images` target pulls the probe images (`alpine:3.20`,
  `python:3.12-alpine`) explicitly. A new `integration` job in
  `.github/workflows/ci.yml` installs/verifies podman, pulls those
  images, and runs `make test-integration` on Ubuntu on every push and
  PR. The job starts **non-blocking** (`continue-on-error`) so the first
  landing cannot break `main`; it is promoted to a required check once
  observed green on `main`. The M2 pod-hardening probes, the M2-T4b exec
  probe, and the M4 gateway probes are therefore verified continuously
  instead of only in dated manual runs (`04a809d`, `60a9a63`).

### M2 — Container Spine — M2-T4b: tool-execution dispatch

- **M2-T4b (this close-out).** Completes M2-T4: the §25 tool-execution
  loop now runs end-to-end. Six commits (`374854d`–`337aaab`):
  [ADR-0024](docs/adr/0024-engine-pod-dispatch.md) +
  [plan](docs/m2-t4b-plan.md) lock the design (one pod per job +
  `podman exec`, code on stdin, a `PodExecutor` seam behind the existing
  hop, the `job_pod.image` posture, a Gate G2 exec-argv arm);
  `internal/jobpod` gains `Exec` + `args_exec.go` + a stdin-capable
  `Client.RunStdin` (a non-zero command exit is a result, not an error);
  the internal API's `execute_code` / `run_tests` / `lint` 501 stubs
  become a real `PodExecutor` dispatch with typed error mapping (404
  no-pod / 409 not-running / 503 not-configured); the `cmd/athanor`
  adapters wire the executor and the engine lifecycle over
  `jobpod.Manager`; and `internal/engine` ensures the pod before the
  `code`-archetype sub-steps and stops it at terminal state (§23.6
  recovery included). Corrected in passing: the `job_pod.image` "fails
  fast at boot" claim was false and would have broken the fresh-clone
  boot, so the daemon warns at boot and refuses dispatch (503) instead
  (ADR-0024 §6). `make check` green. A real-pod end-to-end probe
  (`internal/jobpod/exec_integration_test.go`,
  `TestExec_Integration_RealPod`) proves the exec path against live
  podman — verified 2026-09-30 (macOS / podman 6.0.2 / libkrun) and green
  alongside the five M2 security probes via `make test-integration`.

### M5 — Context Engine (in progress)

- **M5-T6 (this close-out).** Temp 0.0 compaction lands in seven commits
  (`893293e`–`594ae60`, this one): [ADR-0025](docs/adr/0025-compaction.md) +
  [plan](docs/m5-t6-plan.md) lock content-addressed determinism, the §10.3
  treatment matrix, the dedicated `CompactStore`, and the minimal daydream
  driver; `internal/prompt/compact.go` adds the two versioned §11.1
  Internal-Runtime prompts (`CompactDeterministicSystemV1`,
  `CompactSemanticSystemV1`) and the pure `CompactMessages` builders;
  `internal/mce/compact.go` adds `Profile`/`TreatmentFor` (Division is the
  safe default, `code` never compacts), the `Compactor` seam, the §10.3
  `security`/0.0 constants, and `CompactStore.CompactMemory` — the
  content-address cache (`UNIQUE (kind, input_hash)`) makes "same input →
  same output across runs" true even though Ollama at 0.0 is not
  bit-reproducible; migration 0012 adds `compacted_memory`
  (`CHECK (temperature = 0.0)`); `internal/mce/consolidate.go` adds the
  `Consolidator`; `cmd/athanor/compaction_adapter.go` is the security-persona
  adapter (refuses oversize input rather than letting Ollama truncate); and
  `cmd/athanor/daydream.go` is the minimal §17.1 memory-consolidation driver
  (gated by config, power profile, kill switch, and idle; deterministic +
  semantic sources over the event log and accepted docs). The headline test is
  `TestCompactionDeterminism` (an unstable fake compactor proves the cache is
  what makes the output stable). **Gate G5 is closed** — all three arms green
  (byte-exact swap, assembly priority, compaction determinism). The full
  Daydream Engine and the OS AC/battery watcher remain M7-T1/T2; reading
  compacted memos into tier 5 is M6.

- **M5-T5 (this close-out).** The §10.5 context assembly priority queue and
  its eviction ladder land in seven commits (`0e85896`–`b947496`):
  `0e85896` [ADR-0023](docs/adr/0023-context-assembly-priority.md) + the
  [plan](docs/m5-t5-plan.md) lock the decisions (pure tier algebra in
  `internal/prompt`, explicit tier↔§11.2 mapping, ceiling, persisted
  suppression, the read path, the honest tool manifest, and the T5/T8
  content boundary); `ebf08e9` the tier model and ladder — strictly
  bottom-up 7→6→5→4, with tiers 1–3 structurally unreachable from
  `ladderOrder` and a 12-row simulated-pressure table as the acceptance
  criterion; `60540e4` rendering + two-phase `Assemble` — every populated
  §11.2 section is priced per tier, the ladder decides presence, and the
  emitted order stays §11.2 (the Dormant Index carries the §10.4
  `context_swap` invitation, and §11.2 §2 became envelope-aware so the
  prompt never claims "no tools" while a task's `allowed_tools` grant
  some); `75661e0` `ChunkStore.IndexForJob` + migration 0011
  (`idx_context_chunks_job`, index-only); `098d3b2` the engine wiring —
  `ContextProvider` (active chunk → §11.2 §7, Dormant Index → §11.2 §10),
  ceiling = `kv_cache_critical_threshold × persona num_ctx`, suppression
  persisted in `system_state` (`context:evicted:<job-id>`, cleared at
  terminal state, so a §23.6 restart does not resurrect evicted tiers),
  the ladder as the §10.4 `Evictor` seam (signature evolved to take the
  tier weights — ADR-0022 §5 anticipated it), candidate artifacts moved out
  of `extraInstructions` into §11.2 §12 at tier 3 (ADR-0013's 4 KB
  comparison bound now applied engine-side, before assembly), and a
  `kv_cache_assembled` audit row per call; `b947496` the `cmd/athanor`
  adapter + boot wiring, with the MCE runtime now built before the engine.
  **Gate G5's assembly-priority arm is green** (Gate G5 still needs T6's
  compaction determinism). One behavioural consequence is recorded rather
  than hidden: because the ceiling *is* the critical threshold, a normal
  job relieves pressure at assembly time, so §10.4's `critical` arm narrows
  to "the pinned tiers alone no longer fit" — T4's force-evict-and-proceed
  branch remains the seam's contract (unit-tested) but is unreachable from
  a normal job, and T4's end-to-end test was replaced by one asserting the
  stronger property (a pressured job completes, records the eviction, keeps
  its suppression, and never goes critical). No new dependency, no route
  change; migration 0011 is index-only.

- **M5-T4 (this close-out).** The KV-cache monitor lands in four commits
  (`e7b838c`–`79b494e`): `e7b838c` [ADR-0022](docs/adr/0022-kv-cache-monitoring.md)
  + [plan](docs/m5-t4-plan.md) lock the decisions; `f28fadf` the pure
  `mce.Assess(activeTokens, maxContext, config.ContextEngine)` — strictly-`>`
  triggers at the configured 85%/95% thresholds, `>=` floor breach (a full
  window has no room for even one completion token), fail-closed on a
  nonsensical window — with a 15-row simulated-pressure table pinning the
  exact boundaries (0.85 → none, 0.95 → warn, 1.0 → floor_breach);
  `79b494e` the engine gate in `call()`: **every** call appends a
  `kv_cache_pressure` row (category `inference`, §28.1), `warn` audits only
  (the `context_swap` suggestion and the move of oldest non-pinned chunks to
  Dormant are M5-T5's tier work), `critical` force-evicts through the new
  nilable `Evictor` seam and pauses when nothing is evictable, and a floor
  breach pauses with `context_floor_violation` + `trigger: kv_cache_monitor`
  **before the request is built** — Ollama silently truncates at `num_ctx`,
  so "Athanor never silently truncates context" is now enforced per call
  rather than assumed. `max_context` is the persona's `ContextTarget` (the
  `num_ctx` actually loaded, §12.3) so the decision is deterministic and
  testable without a live Ollama; Ollama's `prompt_eval_count` is recorded
  alongside for calibration. Five engine tests derive their windows from a
  measured baseline prompt (the argmax persona's window is shrunk exactly),
  so the pause/warn/critical/evict/eviction-error paths are deterministic
  rather than guessed. The `Evictor` seam is the M5-T5 integration point —
  production wires nil today, the ADR-0021 §10 "trigger is T4" deferral is
  satisfied on the trigger side, and the prompt half remains T5. No new
  dependency, migration, or route: Gate G1 re-proven, Gate G5 untouched.

- **M5-T3 (this close-out).** The active/dormant swap lands in four commits:
  `409ff34` migration 0010 + `internal/mce/active.go` (`Swap` loads the target
  chunk byte-exact, returns the chunk it replaced **intact**, and persists the
  active pointer so a restart resumes the same working set — §23.6);
  `a51cc0e` `context_swap` joins the §25 closed tool set (6 → 7) with
  `POST /internal/v1/jobs/{id}/context_swap`, envelope-gated and dispatched
  through a `ContextSwapper` interface, with Gate G2 route + envelope-bypass
  coverage; `8bbdb0e` the `cmd/athanor` adapter over the chunk store with
  error translation (`mce.ErrNotFound` → 404, swapping disabled → 501) and the
  boot wiring that makes the route live. **Gate G5's byte-exact-swap arm is
  closed.** The engine does not call the tool automatically yet — the trigger
  is M5-T4 (KV-cache 85%/95%) and the prompt integration is M5-T5, the same
  deferral shape `git_operation` used in M3-T5.

- **M5-T2 (this close-out).** The MCE's lossless half lands in seven
  commits: `863bbf0` tree-sitter dependencies + `internal/mce/division`
  (hybrid divider — tree-sitter for Go/Python/JavaScript, structural
  headers for markdown/plain text, fixed-line fallback); `ddf2c8c` the
  P1–P5 property suite (198 files / 5 languages, Go boundary agreement
  **1.0000/0.8872**, reproducing the M5-T1 spike); `8805a2a` migration 0009
  + the `internal/mce` chunk store (deterministic content-derived chunk
  IDs, byte-exact SQLite reassembly, Dormant Index); `efbe3a3` ingestion
  through §21.3 path containment + the three `context_engine.division_*`
  bounds and the `enable_lossless_swapping` gate; `5b6b558` the
  `Summarizer` seam + `wide` adapter at temperature 0.0; `80cb970` the
  daemon boot wiring (a database without migration 0009 fails at boot).
  Decisions: [ADR-0021](docs/adr/0021-mce-chunk-store.md);
  [ADR-0020](docs/adr/0020-division-strategy.md) becomes **Accepted** —
  the tree-sitter dependency is adopted. `internal/mce` does not import
  `internal/llm`, so a future `context_swap` route keeps Gate G2 rule 1's
  intent intact. Gate G5's byte-exact half is proven (division round-trip
  and SQLite round-trip); the swap half is M5-T3.

- **M5-T1 (division-strategy spike, `905de23`).** Three strategies —
  tree-sitter, pure-Go scanners, header-regex — raced over a 196-file /
  1.14 MB corpus. All three satisfied the byte-partition property
  (P1–P5), so the differentiator was boundary quality and dependency
  cost. Findings: [docs/probes/m5-t1-division.md](docs/probes/m5-t1-division.md);
  decision: [ADR-0020](docs/adr/0020-division-strategy.md).

### Security

- **fix(deps): golang.org/x/text v0.37.0 → v0.39.0** — patches
  [GO-2026-5970](https://pkg.go.dev/vuln/GO-2026-5970) (infinite loop on
  invalid input). Reachable from the Reader Mode path: `reader.extractHTML`
  calls `bluemonday.Policy.Sanitize`, which eventually calls
  `norm.Form.Transform`. Still an indirect dependency; `make vuln` is clean.

- **fix(jobpod): noexec on the Job Pod /tmp tmpfs** —
  `args_common.go` mounted `/tmp` `rw,nosuid,nodev`, but §21.2 documented
  `noexec`; the two had drifted. `/tmp` now carries
  `rw,noexec,nosuid,nodev,size=8m`, so a pod cannot stage and execute a
  dropped binary from its scratch space.

- **fix(jobpod): valid Podman seccomp profile path** —
  `args_linux.go` passed `--security-opt seccomp=runtime/default`, but that
  is Docker/containerd spelling: Podman treats any value other than
  `unconfined` as a file path, so every Linux Job Pod failed to start with
  `opening seccomp profile failed: open runtime/default: no such file or
  directory` (all five M2-T6 probes and the M2-T4b exec probe). The flag now
  points at the containers-common default profile
  (`/usr/share/containers/seccomp.json`), which fails closed if absent.

- **fix(deps): golang.org/x/net v0.41.0 → v0.55.0** — patches
  [GHSA-5cv4-jp36-h3mw](https://github.com/tcs76321/Athanor/security/dependabot/1)
  (CVE-2026-25680, moderate): `net/html` parsing of arbitrary HTML
  can consume excessive CPU (denial of service). This is Athanor's
  Reader Mode pipeline exactly — `internal/gateway/reader.go` and
  `markdown.go` parse untrusted fetched HTML with `golang.org/x/net/html`.
  The upgrade also pulls the companion `x/sys` v0.45.0 and `x/text`
  v0.37.0 bumps. No new direct dependencies; `x/net` moves from
  indirect to a direct require (it was already a direct *import* —
  `go mod tidy` normalized the classification). `make check` green;
  Gate G1 (including the rule-6 outbound-HTTP walk) re-proven.

### M4 — Airlock & Gateway (complete; Gate G4 closed)

- **M4-T8 (this close-out).** The adversarial security suite lands in
  four commits (`1ab9ba5` SSRF, `7939b0f` allowlist bypass,
  `1fc3f22` content attacks + scanner hardening, this docs commit +
  behavioral probes). [demo-m4-t8.md](docs/demo-m4-t8.md) is the
  walkthrough and the Gate G4 evidence. The corpora run in CI with
  zero skips: SSRF (every deny-listed CIDR at its boundaries, DNS
  rebinding across the M4-T7 redirect hops, integer-host
  obfuscation at two layers, the `insecureSkipPrivateIPGuard`
  production-wire regression ADR-0017 §4 promised), allowlist
  bypass (typosquat / userinfo / trailing-dot / scheme smuggling /
  CRLF / IDN, with positive controls and per-denial audit
  assertions), and content attacks (10-payload injection corpus
  fail-closed, a ~10 MiB gzip bomb truncated at the streamed cap, a
  redirect-loop bomb bounded by the hop cap). The corpus found and
  fixed two real scanner weaknesses on its first run: the
  role-reassignment pattern was start-of-text anchored (any earlier
  attacker line evaded it — now multiline), and the base64 detector
  required a clean whole-run decode (chained padded blobs evaded it —
  now shape+size gated, fail-closed). Behavioral probes (gated
  `ATHANOR_RUN_INTEGRATION`) pass against the real internet:
  default-deny refuses a real domain; an allowlisted real domain
  fetches + extracts end-to-end (reference run 2026-09-15).
  **Gate G4 is closed**: adversarial suite green + research goal
  end-to-end on allowlisted domains (`TestDiverge_InjectsResearchIntoCandidates`,
  [demo-m4-t7.md](docs/demo-m4-t7.md) daemon walk). M4 (Airlock &
  Gateway) is complete; the next milestone is M5 (Context Engine).

- **M4-T7 (this close-out).** Gateway-backed tools `fetch_url` /
  `search_web` land in six commits (`f459ced` ADR-0019 + plan,
  T7.2 envelope widening + `search_engine_url_template`,
  `b712530` routes + runner + Gate G2, `b787982` redirect hop loop +
  adapter, T7.5 engine research sub-step + §7 amendment, this docs
  commit). [ADR-0019](docs/adr/0019-gateway-tools.md) records the
  decisions; [demo-m4-t7.md](docs/demo-m4-t7.md) is the operator
  walkthrough and the Gate G4 research-goal evidence. Decisions worth
  remembering: the tools are internal API routes dispatched through a
  `ToolGateway` inversion seam (the Core executes the fetch — Job
  Pods have `--network=none`, so the envelope override on a task is
  exactly the "allowlisted internet" capability); the closed set grows
  to six tools but `job_pod.default_tools` stays empty (per-task
  override only); redirects moved inside `Client.Fetch` as a bounded
  hop loop (max 5) with per-hop `Policy.Eval` + rate-limit + pinned
  dial — the first-hop-only policy evaluation was a latent SSRF
  bypass (an allowlisted host could 302 the gateway anywhere), closed
  and regression-tested by `TestFetch_DeniesOffListRedirect`;
  `search_web` is inert until the operator sets a `text/template`
  engine URL and the template host gets no allowlist exemption; tool
  responses are prompt material, so raw bytes are never inlined
  (reader refusals degrade to `mode=raw`; injection-flagged content
  fails closed with 422); a truncated extraction re-fetches once at a
  halved cap (the ADR-0018 deferred decision). The engine research
  sub-step fetches the task's declared URLs before divergence and
  injects attributed markdown into every candidate — soft-fail per
  source. ADR-0019 §7 was amended during implementation: the planner
  output is discarded free text, so sources are task-declared URLs
  (nothing scraped from LLM prose), and transport failures on every
  source no longer escalate. New event names: `research_start` /
  `research_fetch` (`jobs` category, open set — no migration). Gate
  G1 rule 6 re-proven (the adapter builds fetch requests with
  `gateway.NewRequest`); Gate G2 extended with the route-existence
  test and the two new tools in the envelope-bypass corpus.

- **M4-T6 (this close-out).** §21.5 responsibility 6, Reader Mode
  extraction, lands in three commits (`5928d45` deps + ADR-0018,
  `1dc946a` extraction layer, `ea5a9a1` config activation + daemon
  wiring). `internal/gateway/reader.go` is the closed pipeline
  `Client.Fetch → content-type gate → readability.FromReader →
  bluemonday UGCPolicy → renderMarkdown → prompt-injection scan`
  ([ADR-0018](docs/adr/0018-reader-mode.md)). Decisions worth
  remembering: we depend on the *maintained*
  `codeberg.org/readeck/go-readability/v2` v2.1.2 because the
  go-shiori module ARCHITECTURE §2 originally named is deprecated
  upstream; `FromURL` is never called (the gateway stays the single
  fetch point); the extraction *never* falls back to raw HTML; and the
  final markdown passes through the in-tree
  `scanner.PromptInjectionHeuristic` (MinLength=1, same as
  `cmd/athanor/ingress.go`) — a non-clean verdict returns
  `ErrPromptInjection` and no markdown leaves the reader. Fail-closed
  paths: non-HTML/text Content-Type → `ErrNotReadable`; a JS-only page
  (no main content) → `ErrNoReadableContent`; `reader_mode_default:
  false` → `ErrReaderDisabled`. Two new `network` event names,
  `reader_mode_applied` and `reader_mode_rejected`, join the open
  event set (no migration). `renderMarkdown` (`markdown.go`) maps the
  sanitized tree to a closed markdown subset (headings, paragraphs,
  nested lists, http(s)-only links, fenced/inline code, blockquote,
  hr, tables) and is table-tested. The dormant
  `network.reader_mode_default` flag (ADR-0017 §6, `f309500` pattern)
  is now effective: `config.Network.ReaderMode()` resolves it and
  `cmd/athanor/gateway.go:startGateway` returns a `GatewayParts` bundle
  (Client + Reader) constructed at boot. Test evidence: `make check`
  green with the new deps and transitive `golang.org/x/net` v0.41.0 /
  `golang.org/x/sys` v0.33.0 upgrades (Gate G1 re-proven — the M4-T1
  `O_NOFOLLOW` wrappers compile and pass); ~25 new `Test*` functions
  in `internal/gateway/{reader,markdown}_test.go` covering the hostile
  script/iframe/object/form/onerror corpus, the occlusion corpus, the
  text/plain path, the injection fail-closed, the disabled flag, and
  the end-to-end httptest fetch→extract seam T7 will sit on;
  `internal/config/config_test.go` pins `ReaderMode()` default-true /
  explicit-false. ADR-0018 §5 and §6 record the flag + audit
  contracts.

- **M4-T5.4 (this commit).** Gate G1 rule 6 per
  ADR-0017 §2: an AST walk in
  `TestGateG1NoOutboundHTTPOutsideGateway`
  (`internal/gate/gate_test.go`) fails the build
  if any non-test production source under
  `internal/` or `cmd/` references the
  package-level outbound HTTP helpers
  `http.Get`, `http.Post`, or `http.DefaultClient`
  outside the §21.5 gateway package
  (`internal/gateway/`) or the four
  `cmd/athanor/cli*.go` loopback-CLI files
  (`cli.go`, `cli_control.go`, `cli_export.go`,
  `cli_project.go`). The walk is a separate test
  function so the violation counter is per-rule;
  a future contributor who adds a single bad
  call site gets a single, focused failure. The
  inner walk is extracted into the
  `checkOutboundHTTP` helper, which the
  `TestCheckOutboundHTTP` unit test exercises
  against synthetic source: 3 forbidden-selector
  rows (`Get`, `Post`, `DefaultClient` — each
  caught independently), 4 positive controls
  (constructed `*http.Client` with explicit
  timeout, comment-position text, string literal,
  `http.MethodGet` / `http.MethodPost` constants
  — all correctly not flagged), and 1
  multi-violation row (all three caught in source
  order, sorted on output). The 8 subtests prove
  the rule actually catches violations; a
  regression that silently no-ops the walk (e.g.
  always returns nil) trips the unit test even
  if the integration test continues to pass
  against a known-good tree. Companion tests in
  `internal/gate/gate_relpath_test.go` pin the
  rule's data: `TestRule6ForbiddenIdentsPinned`
  pins the forbidden-ident set to
  `{DefaultClient, Get, Post}`;
  `TestRule6AllowedLocationsPinned` pins the
  allowlist to the four CLI files;
  `TestIsUnderGatewayPackage` exercises the
  prefix-match helper across the seven cases the
  walk relies on. The rule uses the same
  `ast.Inspect` shape as the syscall walk in
  rules 3/5 so a reader who knows one rule knows
  the other. Constructed `*http.Client` usage
  (e.g. the LLM client in `internal/llm/client.go`,
  the Job Pod runner in
  `internal/internalapi/runner/httpclient.go`) is
  not in the rule: those callers construct
  explicit timeouts and are sanctioned for
  loopback / Ollama use. The rule targets the
  "I'll just use http.Get" anti-pattern, not the
  explicit-timeout pattern. `make check` clean;
  all 7 gate tests green; Gate G1 strengthened.
- **M4-T5.2 (`225ed38`).** Gateway runtime per
  [ADR-0017](docs/adr/0017-gateway.md). The
  `Client` interface in `internal/gateway/client.go`
  is the §21.5 *only* outbound HTTP surface;
  consumers (M4-T7 tools, M6 credential broker)
  take the interface, not the concrete type, so
  a fake is substitutable in tests. `Client.Fetch`
  orchestrates the full §21.5 flow: `Policy.Eval` →
  per-host token-bucket rate-limit check → fixed
  deny-list header sanitizer (Cookie, Authorization,
  Proxy-Authorization, X-Api-Key, X-Auth-Token,
  X-Secret stripped by name; User-Agent set to a
  fixed Athanor UA) → per-request transport with
  `DialContext` pinned to the IPs the policy
  resolved (the §21.5 DNS-rebinding defense at
  the TCP layer) → streamed response size cap
  (truncate + flag, do not fail) → one `network`
  event appended under `category=network` with
  the full outcome (`fetched` / `truncated` /
  `denied` / `private_ip` / `rate_limited` /
  `error`). The daemon wires the gateway at boot
  via `cmd/athanor/gateway.go` (calls
  `gateway.NewPolicy` from `cfg.Network` and
  `gateway.NewClient` with the production
  `NetworkResolver{}` zero value that delegates to
  `net.DefaultResolver`); failure to construct is
  fatal so an operator who fat-fingers the config
  sees the error at startup, not at first fetch.
  ~14 `Test*` functions cover the Fetch flow
  against `httptest`: happy path, header stripping
  on the wire, fixed User-Agent, oversized
  response truncation, rate-limit denial,
  policy-short-circuit (transport panics if
  invoked — proves the policy runs first),
  private-IP refusal, invalid URL forms, nil
  request, transport error, audit shape (the
  on-the-wire `network` event), pinned-IP dial
  end-to-end (the `httptest` server actually
  receives the request through the pinned dial),
  `NewClient` validation. Total test count in
  `internal/gateway` after T5.2: ~30 `Test*`
  functions, all passing under `-race`. The
  `Policy` exposes a `PolicyOptions.InsecureSkipPrivateIPGuard`
  field that is **test-only**: the production
  `NewPolicy` shorthand never sets it, the daemon
  wire-up never sets it, and a future M4-T8
  regression test will assert the field is `false`
  in production. The flag exists so unit tests can
  dial `httptest` servers bound to 127.0.0.1
  without weakening the production §21.5 §4
  guarantee. Zero new dependencies; the project's
  dep list stays at two (`mattn/go-sqlite3`,
  `gopkg.in/yaml.v3`). Reference run on macOS 14,
  `make check`: `golangci-lint` 0 issues, `go vet`
  clean, `go test -race ./...` all green; Gate G1
  re-proven.
- **M4-T5.1 (`ab082e8`).** Gateway package
  skeleton at `internal/gateway/`. ADR-0017
  documents the §21.5 architecture: `internal/gateway/`
  is the only outbound HTTP door, Gate G1 rule 6
  (added in a follow-up T5.4) will fail the build
  if any other package uses `http.Get` / `http.Post` /
  `http.DefaultClient`, the §21.5 responsibilities
  1–5 land in T5.1/T5.2 and responsibilities 6
  (Reader Mode) and 7 (cloud-inference mediation)
  are explicitly deferred (T6 and M6 respectively).
  T5.1 ships the pure `Policy` value type, the
  `Resolver` interface (so tests inject a
  hand-written map; production wires
  `NetworkResolver{}` → `net.DefaultResolver`), the
  `Eval` method (URL parse → ASCII check → denylist
  → allowlist with suffix-match + explicit `.`
  separator → DNS-rebinding guard via the injected
  resolver), the `matchHost` helper (the
  `evilwikipedia.org` gotcha fix), the
  `nonRoutableCIDRs` deny-list (RFC 1918, loopback,
  link-local, CGN, multicast, unspecified,
  documentation/reserved — parsed once at package
  init via `mustParseCIDRs`), the closed `Decision`
  enum, the five sentinel errors
  (`ErrDeniedOffList`, `ErrDeniedDenyList`,
  `ErrDeniedPrivateIP`, `ErrIDNNotSupported`,
  `ErrInvalidURL`), and ~13 `Test*` functions that
  pin the suffix-match gotcha, the IDN ASCII-only
  constraint, every non-routable CIDR range as its
  own row, the deny-list override, the
  `default_policy: allow` + empty allowlist escape
  hatch, and the "default-deny never consults the
  resolver" durability property. The ASCII-only
  constraint is a deliberate T5 limitation; IDN is
  a T6+ concern that requires the
  `golang.org/x/net/idn` package — see the
  Forward references section of ADR-0017. `make
  check` clean; Gate G1 re-proven.
- **M4-T1 (`5f829b7`).** Path containment library at
  `internal/airlock/paths`. Three layers: `Resolve` (path
  arithmetic — absolute, traversal, NULL bytes), `Validate`
  (mode + structural — device/FIFO, setuid/setgid, symlink
  escape, unexpected executable), and `OpenNoFollow` (kernel —
  `O_NOFOLLOW` defeats a symlink at the final component,
  closing the Lstat→open TOCTOU window). The `O_NOFOLLOW`
  constant is reached through build-tag-gated wrappers
  (`paths_linux.go`, `paths_darwin.go`) that are the only
  files in `internal/` permitted to import `syscall`, gated
  by Gate G1's rule 5 (added in `54d8d7c`). The
  cross-platform fallback `paths_other.go` does not import
  `syscall` and emits a documented warning on unsupported
  GOOSes — the build, not the runtime, is the source of
  truth for which platforms get the kernel-level defense.
  `TestAdversarialCorpus` is the table-driven proof that
  every rejection class in `errors.go` is reachable from
  documented inputs (absolute path, traversal up, traversal
  via subdir, NULL byte, escape symlink, device FIFO, setuid,
  setgid, executable by default, executable with
  `AllowExecutable`, legal file, legal nested file, inner
  symlink with a legal target, missing with `AllowMissing`,
  missing without `AllowMissing`). The setuid / setgid rows
  self-skip on hosts whose filesystem silently drops the
  bit on `chmod` (notably macOS user directories); the
  probes are `modeReportsSetUID` / `modeReportsSetGID` in
  `paths_helpers_test.go`, and the production code is
  unchanged. `TestResolveRejectsUnsafeInputs` is a
  `testing/quick` property test (200 random samples) that
  asserts every (root, rel) input with `rel` starting with
  `/` or `..` returns `ErrAbsolute` or `ErrTraversal`.
  `TestResolveRoundTrip` asserts every legal (root, rel)
  pair produces a path in canonical `Clean` form that
  starts with `root`. `TestOpenNoFollowRejectsFinalComponentSymlink`
  is the behavioral test for the kernel-level defense
  (skips on GOOSes where `noFollowFlag` returns 0). Reference
  run on macOS 14, `make check`: `golangci-lint` 0 issues,
  `go vet` clean, `go test -race ./...` all green; Gate G1
  re-proven (`internal/gate/gate_test.go`).
- **Gate G1 rule 5 (`54d8d7c`).** Preparatory commit for
  M4-T1: Gate G1's AST walk now allowlists
  `internal/airlock/paths/paths_linux.go` and
  `internal/airlock/paths/paths_darwin.go` (full
  repo-relative path, not basename, so a future contributor
  cannot create an unannotated
  `internal/somethingelse/paths_linux.go` and slip through)
  and `allowedInternalSyscallIdents` is a closed set
  containing exactly one identifier, `O_NOFOLLOW`. The gate
  walks every `syscall.X` selector in those two files and
  asserts it is allowlisted — the same shape as the cmd/
  signal-constant check, applied to `internal/`. The
  `gate_relpath_test.go` companion pins the `relPath`
  helper's normalization contract and the sorted
  `allowedInternalSyscallIdentsKeyList` output. The actual
  library ships in `5f829b7`.
- **M4-T4 (`3b41b89`).** Egress pipeline per
  ADR-0015. `internal/airlock/egress` subscribes
  to the append-only event log for
  `category=artifact, event=accepted` rows, runs
  the egress scanner registry (size + zipbomb +
  clamav + yara — no prompt-injection, see the
  T3 close-out), validates the export tree
  through `airlock/paths`, and copies a clean
  export to `<state>/workspace/exports/<project>/<artifact>-<sha12>/`.
  The exporter is best-effort and asynchronous
  (poll on `airlock.egress_poll_interval`, default
  5s); the engine's `artifact_accepted` event is
  durable in the artifact store *before* the
  event row is appended, so a crash between
  append and export means the next daemon boot
  re-exports on the next poll cycle. The export
  is idempotent: the SHA-12 suffix is the content
  hash, so re-writing the same export is a no-op.
  The same `/internal/v1/exports/<id>` API serves
  the manual `athanor export` CLI subcommand
  synchronously. `internal/api.SetManualExporter`
  is the seam between the asynchronous pipeline
  and the synchronous CLI; the interface keeps
  the `internal/api` package free of the egress
  import (Gate G1 keeps the dependency graph
  narrow). `make check` clean.
- **M4-T3 (`28e53cc`).** Pluggable scanners. The
  `Scanner` interface in `internal/airlock/scanner`
  is pure, streaming-aware, and explicit-verdict
  (`VerdictClean` / `VerdictUncertain` /
  `VerdictRejected`); the per-pipeline registry's
  `RunAll` returns the most-severe verdict across
  all scanners. In-tree scanners: `size`
  (configurable byte cap, default 100 MiB),
  `zipbomb` (decompression ratio + entry count,
  defaults 100x and 10k), `heuristic` (the
  prompt-injection keyword scanner, gated on a
  2 KiB long-prompt threshold; only the
  `PipelineUserPrompt` pipeline uses it). The
  ClamAV and YARA adapters live in
  `cmd/athanor/scanners/`; Gate G1's AST walk now
  allowlists that directory for `os/exec` (the
  same shape as the M2 production Podman client's
  named-file exception, extended from a single
  file to a directory — see the `54d8d7c` /
  `28e53cc` allowlist evolution). Scanner-absent
  at construction degrades to `VerdictUncertain`
  at scan time: a named scanner the registry
  cannot instantiate (e.g. "clamav" without a
  `clamdscan` binary on PATH) is fail-closed, so
  the pipeline refuses rather than silently
  passes. The M3-T1 ADR-0015 four-crossing table
  is the durable record of "which scanners run
  where": ingress is the full set (heuristic +
  size + zipbomb + clamav + yara), egress
  intentionally omits the prompt-injection
  scanner (LLM-generated data is not adversarial
  to itself), and `user_prompt` is the heuristic
  only over the 2 KiB threshold. `make check`
  clean.
- **M4-T2 (`0f727b0`).** Ingress pipeline per
  ADR-0015. `internal/airlock/ingress` watches
  `<state>/workspace/inbox/` with `fsnotify`,
  routes new files through `airlock/paths` for
  path-containment (T1) and the per-pipeline
  scanner registry for byte + zipbomb + (optional)
  prompt-injection scanning, then disposes to
  `.processed/` (clean) or `quarantine/` (rejected
  or uncertain). The `quarantined_files` table
  (migration 0008) records every quarantine with
  the deciding scanner's reason keyed by SHA-256;
  the `QuarantineRepo` exposes `Put` / `Get` /
  `ListByReason` for the operator's audit
  workflow. The watcher is bound to the daemon's
  lifetime; deferred `Close` drains the pending
  queue before the process exits. The same scanner
  registry is reused for the egress pipeline (T4)
  — one registry, three pipeline selections. The
  audit row carries a synthetic `event` key (the
  row's primary dispatcher: `accepted`,
  `quarantined`, `rejected`, `duplicate_ignored`)
  so a SQL filter on `events.data_json` can find
  rows without parsing JSON. `make check` clean.

### M3 follow-ups

- **`Repository.Transition` race guard (`b9f0bee`).** When the
  in-memory read observes the same state another writer just
  committed (`current.State == to`), the function returns
  `ErrConcurrentTransition` instead of `IllegalTransitionError`.
  The §8.2 state machine has no self-loops, so the only way
  this happens in production is a race; the loser of two
  concurrent transitions now consistently sees the race error
  rather than a self-loop error. The pure `ValidateTransition`
  function is unchanged (its `state_test.go` self-loop
  assertions still hold). Sibling test
  `TestConcurrentTransition_DifferentTargetsRacesCAS`
  exercises the SQL CAS branch on a different-target race so
  both layers are pinned.

- **`Engine.Enqueue` concurrency cap is now atomic (test-only
  symptom: `TestEnqueueRespectsConcurrencyCap` flaky).**
  The polling loop did `LoadInt64(&inFlight) < max` then
  `AddInt64(&inFlight, 1)` as two separate ops; under
  contention two goroutines could both pass the check and
  both increment, silently exceeding the live cap. Replaced
  with a single `CompareAndSwapInt64` so reservation is
  atomic: the second CAS observes the first increment and
  retries. The live-cap behavior (re-read on every poll,
  mid-flight profile changes honored) is unchanged; the
  polling ticker still backs off 50 ms when the cap is full.
  `TestEnqueueRespectsConcurrencyCap` (M1-T8.4) is the
  pinned contract.

- **`MinJudgeConfidence = 0` end-to-end (`174f3a4`).** The
  §19.3 deterministic guard is now reachable as a disabled
  mode through config. The field is now `*float64` (mirroring
  the existing `*bool` pattern) so the operator can
  distinguish "unset" (use the default 0.7) from "explicitly
  zero" (disable). A previous version of
  `internal/engine/compare.go` overrode an explicit 0 back to
  0.7 inside the engine, making the disabled mode unreachable;
  that override was removed and the rescue in
  `internal/config/defaults.go` was updated to honor the
  pointer. New helper `Execution.MinJudge()` returns the
  resolved float64 with the default applied. Tests in
  `internal/engine/compare_threshold_test.go` (end-to-end
  through `phaseCompare`) and `internal/config/config_test.go`
  (load layer in isolation) pin the contract in both layers.

- **Dormant `Execution` flags marked deferred (`f309500`).**
  `require_tests_for_code`, `require_documentation_for_code`,
  and `compare_before_accept` are declared + defaulted to
  `true` so the shipped example config validates and parses,
  but the engine does not yet consult them. Operators who
  set any of these to `false` today will see no behavior
  change; they become effective in M6/M7. The deferral is
  documented inline in `config.example.yaml` and
  `ARCHITECTURE.md` so operators are not silently lied to.

- **`e.cfg` nil guards in engine (`834b8a8`).** Defensive
  `e.cfg == nil` checks added in `phaseCompare`,
  `phaseDivergeN`, and the engine's `call` helper, matching
  the existing guard in `resolveMaxReflectionLoops`. No
  production path constructs an Engine with `nil` cfg, so
  this is purely defensive consistency; the guards surface a
  clear error rather than a nil-pointer panic if a future
  caller makes that mistake.

- **`DecideWinner` always returns non-empty `Reasons`
  (`7b787d5`).** The pure function now appends a one-line
  engine annotation to the `Reasons` slice on every branch
  (disabled, no-record, satisfied, downgrade). The `comparison`
  audit row the engine writes is then guaranteed to have
  something to read in a post-mortem, even when the LLM
  returned an empty `reasons` array. Existing
  `TestDecideWinner` table tests still pass; the new
  `TestDecideWinner_ReasonsAlwaysNonEmpty` pins the
  post-mortem-readability contract across all five branches.

- **Integration-test gating documented (`ccbda5c`).** A new
  "Integration (behavioral) security probes" section in
  `DEVELOPMENT.md` explains why the five behavioral probes
  in `internal/jobpod/security_test.go` are gated by
  `ATHANOR_RUN_INTEGRATION=1` and skipped in CI. The
  structural argv regression test and the LLM-isolation
  tests run in CI; the integration probes run on a
  developer's machine with a real `podman` runtime. The
  reference run on 2026-08-30 (macOS 14 / podman 5.8.2 /
  applehv) passed all five.

### M3 — Dialectical Loop v1 (started)

- **M3-T1 (close-out, `62ae865`).** Four follow-up fixes landed
  after the M3-T1 phase executor was merged: (1) `phaseReflect`
  re-fetches the Job before reading the reflection counter — the
  `j` parameter passed to phase handlers is a snapshot taken at the
  top of the `Run` loop, so the in-memory `RecoveryFlag` lags the
  DB by one iteration; (2) `engine.Run` no longer clears
  `RecoveryFlag` values prefixed with `"reflect-"`, so the reflection
  counter survives between `Run` iterations (otherwise the counter
  resets to 0 after every successful step and the budget check
  never fires); (3) `phaseEvaluate` is now idempotent — candidates
  that already have an `EvaluationRecord` for this job are skipped,
  preventing re-evaluation of past cycles' proposals and making
  the test-time verdict queue sized correctly; (4) `phaseReflect`
  enforces the budget *after* bumping the counter but *before*
  re-entering `diverging`, so the budget check fires immediately
  on the last allowed iteration rather than wasting a divergence +
  evaluation cycle. The E1/E2/E4/E5 dialectical-loop test suite
  (`internal/engine/multicandidate_test.go`) lands with the fix:
  3-candidate happy path, all-fail reflection budget exhaustion,
  §19.3 comparison downgrade to `previous`, and the
  no-passing-candidate `failed` path. All assertions exercise
  `phaseCalls()` to prove the per-phase LLM call count, proving
  the §8.2 state machine structure rather than just the end
  state. Reference run on macOS 14, fake Ollama, `make check`:
  `golangci-lint` 0 issues, `go vet` clean, `go test -race ./...`
  all green, Gate G1 (`internal/gate/gate_test.go`) and Gate G2
  (`internal/gate/gate_g2_test.go`) both pass.
- **M3-T1 (`9cb4ccd`).** Full §8 phase executor in
  `internal/engine`. Six phases wired to the §13.1 Dialectical
  Loop: `phasePlan` (tall persona, temp 0.2), `phaseDivergeN`
  (main, temp 0.7–1.1, N candidates per `cfg.Execution.
  DivergenceCandidates`), `phaseEvaluate` (security, temp 0.0,
  per-candidate `EvaluationRecord` persistence), `phaseReflect`
  (main, temp 0.6–0.8, budgeted retry), `phaseSynthesize` (main,
  temp 0.2, with the M2-T4 `code` archetype sub-steps), and
  `phaseCompare` (security, temp 0.0, with the §19.3 deterministic
  guard downgrading an LLM `winner: new` verdict when no
  `EvaluationRecord` has `better_than_previous: true` with
  confidence > `min_judge_confidence`). Each phase persists its
  transition before the next runs (§8.2). The recovery-flag
  counter for reflection is co-opted on `RecoveryFlag` with a
  `"reflect-N"` prefix; M3-T4 will move it to a typed counter in
  `system_state` (per the comment in `internal/engine/reflect.go`).
  Tests: `internal/engine/engine_test.go` (M1 path still
  green) and `internal/artifact/store_test.go` (new
  `LatestAcceptedByProject` query for §19.3).
- **M3-T1 (`9e99e20`).** `EvaluationRecord` schema and repository.
  New table `evaluation_records` (migration 0007) with the
  §19.2 field set: artifact_id, compared_against, score,
  passed_tests, failed_tests (JSON list), missing_criteria (JSON
  list), security_issues (JSON list), style_issues (JSON list),
  better_than_previous, confidence, summary, created_at. The
  repository (`internal/evaluation/repo.go`) writes the row and
  the audit `events` row in one transaction so a crash between
  data and audit cannot leave a record without its footprint
  (mirrors the §8.2 transition pattern and the
  `artifact.NewVersion` pattern). List-by-job ordering is
  deterministic (created_at ASC, id ASC tiebreaker). The package
  imports only `store` and `ids` — no engine, job, artifact, or
  project dependency, so it cannot form an import cycle and a
  unit test can exercise it without booting any other package.
  Tests: `internal/evaluation/repo_test.go` (Create, Get,
  ListByJobOrdering, ListByJob across multiple jobs).
- **M3-T1 (`c73a115`).** Full §8.1 state machine and transition
  table. The 13 §8.1 job states are all accepted by the schema
  (migration 0004 was the CHECK constraint; this commit
  wires the Go-side `CanTransition` table to match). The engine
  dispatches every state to a dedicated phase handler in
  `phases.go`; every transition is committed before the next
  phase runs (§8.2 crash safety). The phase graph is now:
  `queued → context_building → planning → diverging (N) →
  evaluating → [reflecting ↔ diverging]* → synthesizing →
  comparing → completed | failed`, with the `paused` terminal
  for §22 kill-switch and `awaiting_approval` (M6) reachable
  from `comparing`. `internal/job/state_test.go` covers the
  full transition table (legal moves accepted, illegal moves
  rejected). `internal/engine/recovery_test.go` proves a
  kill-mid-phase resumes from the last committed state.

- **M3-T2 (close-out, 6 commits).** The evaluation phase
  ships end-to-end: the §19.1 rubric drives per-archetype
  acceptance checks, the new `/internal/v1/jobs/{id}/lint`
  route extends the tool envelope (Gate G2 re-proven), the
  §19.3 deterministic guard is now a pure function
  (`DecideWinner`), the per-phase wall-time budget emits a
  `context_deadline_exceeded` audit row, and the
  per-task probe in `spikes/m3-t2-probe/` exercises 5
  code-archetype goals against the rubric. Architectural
  decisions are recorded in `docs/adr/0011–0014`. The M2-T4
  pod sub-steps that lived in `phaseSynthesize` are gone
  (tests now run once per candidate in `evaluating`); see
  ADR-0014 for the rationale. `make check` is clean: `golangci-lint`
  0 issues, `go vet` clean, `go test -race ./...` all green;
  Gates G1 and G2 re-proven. Per-task commits:

  - `M3-T2: drop M2-T4 pod sub-steps from phaseSynthesize (ADR-0014)` — `a4e2362`
  - `M3-T2: per-archetype evaluation rubric (commit 2.2)` — `4d81540`
  - `M3-T2: per-task linter via /internal/v1/jobs/{id}/lint route + ruff adapter (commit 2.3)` — `f09380d`
  - `M3-T2: per-phase wall-time budgets apply to LLM calls (commit 2.4)` — `baa86bd`
  - `M3-T2: extract §19.3 comparison as DecideWinner pure function (commit 2.5)` — `bc68ebc`
  - `M3-T2: per-task probe — 5 code goals, rubric coverage report (commit 2.6)` — `97aed91`

- **M3-T3 (close-out, 4 commits).** Comparison phase
  hardening: (1) the comparison prompt now includes a
  "Previous-record summary" section so the LLM judge can
  calibrate "better than previous" against how the previous
  itself scored (commit 3.1); (2) the supersede + accept
  transition is now atomic via `artifact.Store.SupersedeAndAccept`
  — a crash mid-swap can no longer leave a project with
  zero accepted artifacts, and the §9.3 status flow gains
  the `accepted → superseded` edge (commit 3.2);
  (3) `parseComparisonVerdict` trims whitespace before the
  closed-set check and reports unknown winners via a typed
  `errUnknownWinner` (no more silent downgrade to "none"),
  with the engine auditing the downgrade as
  `comparison_unknown_winner_downgraded` (commit 3.3);
  (4) the `DecideWinner` table tests gain 6 new rows
  covering the upper-boundary case (confidence just above
  threshold), multi-record ties, and the explicit
  non-promotion of "previous" / "none" verdicts even when a
  record would back "new" (commit 3.4). `make check` clean;
  Gates G1 + G2 re-proven. Per-task commits:

  - `M3-T3: comparison prompt includes previous-record summary` — `2fbae3c`
  - `M3-T3: atomic supersede+accept via SupersedeAndAccept` — `ce24cca`
  - `M3-T3: trim comparison winner; audit unknown-value downgrades` — `e6b487f`
  - `M3-T3: DecideWinner table tests for ties + boundaries` — `a5da467`

- **M3-T4 (close-out, 3 commits).** Reflection phase
  hardening: (1) the reflection counter is now a typed
  `system_state` row (`reflect:counter:<job-id>`) instead
  of co-opting `jobs.recovery_flag` with a `"reflect-N"`
  string; the `engine.Run` `HasPrefix("reflect-")` guard
  is gone (commit 4.1); (2) the budget is now a config
  field (`execution.max_reflection_loops`, default 2) read
  via `e.resolveMaxReflectionLoops` instead of a hard-coded
  constant (commit 4.2); (3) `validateCross` rejects
  non-positive `max_hard_task_variations` and
  `max_reflection_loops` values at config load (commit
  4.3). `make check` clean; Gates G1 + G2 re-proven.
  Per-task commits:

  - `M3-T4: typed reflection counter in system_state` — `6956a1f`
  - `M3-T4: Execution.MaxReflectionLoops config field` — `dbe3478`

- **M3-T5 (1 commit).** Widens the closed tool
  envelope to include `git_operation` for the
  M3-T7 work that records accepted artifacts to a
  project-local git repo. The actual call site is
  M3-T7 work; this commit only widens the closed
  set and the matching test. Per-task commit:

  - `M3-T5: git_operation tool in closed set` — `7ef6d34`

- **M3-T6 (1 commit).** Crash-recovery E2E coverage
  at the two phase boundaries the M1-T8 close-out
  did not exercise: `StateDiverging` (the job
  enters divergence but no candidate artifacts
  are persisted yet) and `StateEvaluating` (the
  job enters evaluating but no evaluation records
  are persisted). Per-task commit:

  - `M3-T6: crash-recovery at mid-diverging + mid-evaluating` — `d85a886`

- **M3-T7 (1 commit).** Dialectical-vs-single-shot
  quality probe scaffold: defines the
  `dialecticalResult` data contract and the
  loopback-HTTP client the three sub-measurements
  (T-a calibration, T-b stability at T=0, T-c
  diversity Jaccard) will consume. The actual
  experiments land in follow-up work. Per-task
  commit:

  - `M3-T7: dialectical probe scaffold (T-a/b/c contract)` — (this commit)

### M2 — Container Spine (continuing)

- **M2-T6.** Security test suite closes Gate G2. Two layers: a
  structural argv regression test
  (`TestGateG2JobPodArgvCannotEscape` in
  `internal/gate/gate_g2_test.go`) that runs in CI and
  grep-blocks `--net=slirp4netns`, `podman.sock`, and host-FS
  bind-mount sources from the argv source files; and five
  behavioral probes in `internal/jobpod/security_test.go`
  gated by `ATHANOR_RUN_INTEGRATION` that bring up real
  hardened pods and assert `wget` to the internet fails, both
  Ollama host aliases fail, the podman socket is absent,
  writes to the rootfs are read-only-denied with the pod's
  `/` showing an `overlay` mount, and the pod's env is
  free of secret patterns. Every probe appends a row to
  the `events` table (category `podman`) with the script,
  exit code, result, and elapsed ms — the audit trail
  satisfies the "failures logged as security events"
  acceptance. Decisions: ADR-0010. Plan: `docs/m2-t6-plan.md`.
  Evidence: `docs/demo-m2.md`. Reference run 2026-08-30 on
  macOS 14 / podman 5.8.2 / applehv: all five probes pass
  in ~7s combined; CI structural test green;
  `make test-race` clean. No new dependencies. Gate G2
  is fully green and M2 is complete; M3 (Dialectical Loop
  v1) is unblocked.
- **M2-T5.** Terminal-state cleanup + token-dir revocation
  on supervisor exit. `internal/jobpod/manager.go` removes
  the in-memory pod entry when the supervisor observes a
  terminal `podman inspect` result (`exited` / `stopped`).
  The token dir is unmounted in the same supervisor tick,
  so the per-job bearer secret never outlives the pod. The
  `make test-integration` target is added so the orphan-reap
  test (M2-T2's startup sweep) is opt-in per the existing
  convention. Three commits: `379a6c9` (sweep wiring),
  `5d13221` (test-integration target), `83f90e7` (terminal-
  state drop).

- **M2-T4.** Internal API `execute_code` and `run_tests` routes
  with a per-job tool envelope (ARCHITECTURE §25). Closed set of
  two tools lands in `internal/toolenvelope`; per-task override
  via `tasks.allowed_tools_json` (migration 0006); the handler
  enforces the envelope server-side and returns 403 with an
  audit event `tool_disallowed` on rejection. The engine
  decides when to call (sub-steps in `phaseSynthesize` for the
  `code` archetype; text/document/data/media skip them and
  complete via the M1 walking skeleton). The production
  `*internalapi/runner.HTTPClient` talks to the loopback
  internal API with the per-job bearer token retrieved from
  `jobpod.Manager.TokenFor(jobID)` — the engine is just
  another client of the same surface. Decisions: ADR-0009.
  Structural proof: Gate G2 extended in
  `internal/gate/gate_g2_test.go`
  (`TestGateG2ToolEnvelopeBypassImpossible` greps every
  handler file for `a.tools.EnvelopeFor`; the route-count test
  grows from 3 to 5 to cover the new routes). Behavior: 4
  commits (`chore: add tool envelope package + per-job
  allowlist config` `ef0f4b9`, `docs: ADR-0009 engine-pod-wiring`
  `f7674a3`, `M2-T4: internal API execute_code + run_tests
  routes with allowlist` `8ed7ee9`, `M2-T4: engine sub-step pod
  execution + production wiring` `843e123`). All
  internalapi + engine + project + gate tests green;
  `make test-race` clean; Gate G1 still passes. No new
  dependencies.
- **M2-T3.** Per-job tokens (16-byte random hex, mounted at
  `/run/athanor/token` via the existing bind-mount argv) plus
  the `/internal/v1/` HTTP surface behind a bearer-token auth
  middleware. Three routes in M2-T3 scope: GET job context, POST
  heartbeat, POST log. `crypto/subtle.ConstantTimeCompare` guards
  the bearer; per-job binding via `r.PathValue("id")` ensures a
  token for job A is rejected on job B. Decisions: ADR-0008.
  Structural proof: Gate G2 in `internal/gate/gate_g2_test.go`
  (no `internal/llm` import, `ConstantTimeCompare` present in
  middleware, every route wrapped in `authMiddleware`).
  Behavior: 6 commits (`1fc6116` token dir, `90938a9` auth
  middleware, `aa4e354` handlers, `18d684a` Gate G2, `ba54a49`
  daemon boot wiring, ADR-0008). All 26 internalapi tests +
  Gate G2 tests green; `make test-race` clean. No new
  dependencies.

### Foundation layer (F1–F6)

- **F6.** Initialize `CHANGELOG.md`. One line per M#-T# entry from now
  on; this section is the durable record of layer transitions.
- **F5.** Add `make bench` target and `BenchmarkRunFullChain`. Baseline
  numbers recorded in `docs/benchmarks/engine-m1.txt` (2.32 ms per M1
  chain on Apple M2 Max, fake Ollama, no network). M3 multi-candidate
  evaluation will be compared against this baseline.
- **F4.** Complete truncated M1-T8 sentence in
  `docs/probes/m1-quality-probe.md` and add a "What M1-T8 Did NOT
  Test" section that pre-declares the M3-T7 probe's scope. M3-T7
  must cover multi-candidate divergence, evaluating/reflecting phases,
  Job Pod test execution, multi-language code, large-context retrieval,
  hallucination rate, strategy-mining signal, HITL latency, daydreaming,
  and OS watcher behavior — none of which M1-T8 measured.
- **F3.** Document what `internal/gate/gate_test.go` proves and what
  it does not. Gate G1 is a structural containment guarantee (no
  tool-execution imports, no raw `syscall` in agent code, signal-
  constant-only `syscall` in `cmd/`, single named file allowlist for
  `os/exec`); it is not a behavioral guarantee against prompt
  injection or unsafe LLM outputs.
- **F2.** Replace prose README "Status" section with a structured
  three-block layout: "What works today (M0 + M1 + M2-T1 + M2-T2)",
  "What's next (M2 finish)", "What's deferred (M3..M7)". The block is
  updated as the final step of every layer transition.
- **F1.** Verify the `LICENSE` file is GNU AGPL v3 and surface it in
  the README preamble with a one-line `License: [AGPL-3.0](LICENSE)`
  badge. LICENSE was already present and referenced in
  `DEVELOPMENT.md`; this makes the license visible at a glance for
  any newcomer.

## Prior work (pre-changelog, summarized)

The 57 commits before F1 are summarized below by milestone. Full
history is in `git log`.

### M2 — Container Spine (in progress)

- **M2-T2.** `internal/jobpod` package: types/errors/Client interface,
  Manager impl (Start, Stop, Get, Supervise), Sweep on daemon boot,
  per-platform hardening flag builders (common + Linux seccomp +
  Darwin no-op), and tests. Wire the manager into daemon boot for a
  startup orphan sweep. Production `os/exec` client lives in
  `cmd/athanor/jobpod_client.go` (the only file allowed by Gate G1).
  Decisions: ADR-0007.
- **M2-T1.** Rootless Podman lifecycle spike (`spikes/podman-lifecycle`).
  Seven §21.2 containment checks pass on macOS 14 + podman-machine
  5.8.2 + applehv. ADR-0007 documents the seven checks, the macOS-
  only validation scope, and the seccomp caveat.
- **M1-T8.4.** Wire `PowerManager.MaxConcurrentJobs()` into the
  engine's concurrency cap. M1-T8 follow-up integrated.

### M1 — Walking Skeleton (code-complete)

- **M1-T8.** Quality probe against a live Ollama. Ran 2026-08-26
  with `gemma4:12b-mlx`; 5/5 acceptance-criteria adherence across
  text/code/document archetypes. Per-model timings and findings:
  `docs/probes/m1-quality-probe.md`. Three follow-ups integrated
  on 2026-08-26: M1-T8.1 (synthesis preamble suppression prompt
  fix), M1-T8.2 (default planning budget 120s → 300s), M1-T8.3
  (synthesizing-phase crash-recovery test).
- **M1-T7.** CLI client (`cmd/athanor/`): `project create`,
  `goal submit`, `job watch`, `artifacts`, `freeze`, `unfreeze`,
  `init`. HTTP API in `internal/api/`. End-to-end test
  `TestEndToEndWalkingSkeleton` is the Gate G1 demo.
- **M1-T6.** Kill switch (`internal/control`). Frozen state
  persists in `system_state` and survives restarts. Unfreeze
  requires a reason. Migration 0005.
- **M1-T5.** Artifact model (`internal/artifact`). Draft creation,
  supersede chain (linear, version-incrementing), SHA-256 content
  hashes, status flow per §9.3.
- **M1-T4.** Job state machine (`internal/job`). All 13 §8.1
  states accepted by schema (migration 0004). M1 transition table
  is the §8.2 subset that M1 actually exercises; `evaluating`/
  `reflecting`/`awaiting_approval` are reachable in M3/M6 per
  ADR-0001. CAS-style transitions per ADR-0006.
- **M1-T3.** Prompt assembly (`internal/prompt`). Deterministic,
  byte-identical output for identical inputs. §11.2 section order
  reserved; M5 fills slots 7-12. Per-section token accounting.
- **M1-T2.** Context feasibility check (`internal/llm/feasibility.go`).
  Floors are role-scoped, not task-scoped (ADR-0002). Pauses the
  job and emits a `context_floor_violation` event on violation
  rather than silently reducing context.
- **M1-T1.** Ollama client + persona registry. The five fixed
  roles (`wide`, `tall`, `main`, `security`, `alternative`) are
  resolved from configuration; missing any role fails boot
  loudly.

### M0 — Foundations

- **M0-T8.** CI: `vet` + `test -race` + `golangci-lint v2.13` on
  push. `make check` is the per-commit contract. `make hooks`
  installs the pre-push gate.
- **M0-T7.** Loopback-only HTTP server. `server.LocalhostAddr`
  rejects non-loopback hosts outright (fail closed).
- **M0-T6.** Append-only EventLog API (`store.AppendEvent`).
  `events` table is DB-enforced append-only via `BEFORE UPDATE/
  DELETE … RAISE(ABORT)` triggers (migration 0001). Query
  surface: `store.QueryEvents` with category/job/project filters.
- **M0-T5b.** Schema migrations 0001 (execution spine), 0002
  (learning/control), 0003 (canonical enum values per ADR-0005),
  0004 (job-state CHECK per ADR-0006), 0005 (system_state). All
  forward-only, backup-before-migrate, FK-checked at COMMIT.
- **M0-T5a.** SQLite store: `mattn/go-sqlite3` with CGO, single
  connection, WAL, `synchronous=NORMAL`, `busy_timeout=5000`,
  `foreign_keys=ON`. Decisions: ADR-0003, ADR-0004.
- **M0-T4.** Migration runner. Pre-migration backup via
  `VACUUM INTO`. Each migration in its own transaction with
  `PRAGMA foreign_key_check` gating the commit (per ADR-0006
  recipe).
- **M0-T3.** Category-tagged structured JSON logging to
  `state/logs/`. Per-category files with size-based rotation
  (10 MiB / 5 files). Closed set of categories from §28.1.
- **M0-T2.** Config loader: strict YAML, built-in defaults,
  `config.example.yaml` matches defaults (test-enforced). Custom
  `Duration` type that rejects bare numbers.
- **M0-T1.** Go module + project layout (`cmd/`, `internal/`,
  `migrations/`, `spikes/`, `docs/`). AGPL-3.0 license.


