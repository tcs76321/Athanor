# Developing Athanor

Short guide for working on this repository. The authoritative design lives in [`ARCHITECTURE.md`](ARCHITECTURE.md); the build order in [`ROADMAP.md`](ROADMAP.md).

## Build & test

**CGO is required.** `internal/store` uses `mattn/go-sqlite3` so sqlite-vec can be loaded at runtime later (task-000 findings: `docs/sqlite-setup.md`, decision: [ADR 0003](docs/adr/0003-sqlite-driver-cgo-single-connection.md)).

```bash
make build        # CGO_ENABLED=1 go build ./...
make test         # go test ./...
make test-race    # go test -race ./...
make vet          # go vet ./...
make run          # run the daemon locally
```

Don't run bare `go build` / `go test` — they silently drop CGO and fail on the sqlite3 driver. The Makefile sets the flag for you, and CI enforces the same targets.

**Toolchain.** The module pins `toolchain go1.27.2` (CI installs 1.27.2). Run `make lint` with **golangci-lint v2.15.0 or newer** — older releases read Go export-data version 4 and cannot load the version 5 that go1.27.2 emits (you'll see `cannot decode ... export data version 5`). CI builds/downloads v2.15.0 via the lint action.

### Dependencies

The project stays deliberately lean. Every direct dependency is pinned
by an executable allowlist in `internal/deps/deps_test.go`
(`allowedDirectDeps`), so a dependency cannot be added or removed
without a deliberate, reviewable edit to that list. Today there are
sixteen direct deps:

| Package | Why |
|---|---|
| `mattn/go-sqlite3` | persistent state (CGO, ADR-0003) |
| `gopkg.in/yaml.v3` | config loading |
| `github.com/fsnotify/fsnotify` | §21.3 ingress filesystem watcher (M4-T2) |
| `codeberg.org/readeck/go-readability/v2` | §21.5 Reader Mode extraction (M4-T6). The maintained continuation of the deprecated go-shiori module; see [ADR-0018](docs/adr/0018-reader-mode.md) §1. Only `FromReader` is ever called — `FromURL` would open a second egress path past the gateway, and Gate G1 rule 6 makes that a build break. |
| `github.com/microcosm-cc/bluemonday` | Reader Mode sanitization (UGCPolicy) before markdown rendering |
| `golang.org/x/net` | HTML parsing for Reader Mode (`net/html`) — direct import since M4-T6; kept at ≥ the patched release for CVE-2026-25680 |
| `github.com/tree-sitter/go-tree-sitter` | §10.1 lossless division runtime (M5-T2; ADR-0020/ADR-0021) |
| `github.com/tree-sitter/tree-sitter-go` | Go grammar for the divider |
| `github.com/tree-sitter/tree-sitter-python` | Python grammar for the divider |
| `github.com/tree-sitter/tree-sitter-javascript` | JavaScript grammar for the divider |
| `github.com/tree-sitter/tree-sitter-typescript` | TypeScript/TSX grammar for the divider (ADR-0128) |
| `github.com/tree-sitter/tree-sitter-rust` | Rust grammar for the divider (ADR-0128) |
| `github.com/tree-sitter/tree-sitter-java` | Java grammar for the divider (ADR-0128) |
| `github.com/tree-sitter/tree-sitter-ruby` | Ruby grammar for the divider (ADR-0128) |
| `github.com/tree-sitter/tree-sitter-php` | PHP grammar for the divider (ADR-0128) |
| `github.com/tree-sitter/tree-sitter-bash` | Bash grammar for the divider (ADR-0128) |

Adding a dependency is a project decision (AGENTS.md), not an agent
decision — surface it in the plan. Ratification is adding the module
path to `allowedDirectDeps` in the same commit.

### Integration (behavioral) security probes

The behavioral probes are opt-in: they are gated by the
`ATHANOR_RUN_INTEGRATION=1` env var, bring up **real** rootless Podman
pods, and (for the gateway probes) reach the **real** internet. They are
deliberately outside `make check` (which must stay fast and hermetic) and
run instead in a dedicated, **required** CI job — `integration` in
`.github/workflows/ci.yml`.

| Probe | File | Needs |
|---|---|---|
| Five pod-hardening probes (network, Ollama, podman.sock, host FS, credentials) | `internal/jobpod/security_test.go` | `podman` + `alpine:3.20` |
| M2-T4b exec probe (`TestExec_Integration_RealPod`) | `internal/jobpod/exec_integration_test.go` | `podman` + `python:3.12-alpine` |
| Two M4-T8 gateway probes (default-deny; allowlisted fetch + extract) | `internal/gateway/integration_test.go` | internet access (`example.com`) |

Run them locally exactly as CI does:

```bash
make integration-images               # pulls alpine:3.20 + python:3.12-alpine
make test-integration                 # ATHANOR_RUN_INTEGRATION=1, both packages
```

`make test-integration` covers **both** packages — `internal/jobpod/...`
and `internal/gateway/...` — so the gateway probes are no longer
orphaned. Reference runs: 2026-08-30 (pod probes, macOS 14 / podman 5.8.2
/ applehv), 2026-09-15 (gateway probes), and 2026-09-30 (exec probe,
macOS / podman 6.0.2 / libkrun) — see
[`docs/demo-m2.md`](docs/demo-m2.md) and
[`docs/demo-m4-t8.md`](docs/demo-m4-t8.md).

The structural tests (the M2 argv + envelope gates, and the M4-T8 SSRF /
bypass / content corpora) still run in `make check`; the integration
probes are the behavioral double-check, now executed on Ubuntu in CI as
well as on a developer's machine. The `integration` job is a **required**
check (F3-T7): it carries no `continue-on-error`, so a red probe fails
`main`.

FTS5 is compiled into the build via the `sqlite_fts5` build tag, which the
Makefile exports as `GO_TAGS` for every build and test target and which CI
passes to golangci-lint (`--build-tags sqlite_fts5`). Never build or test
with a bare `go` command: a tag-less binary fails the `store.CheckFTS5`
boot preflight with a named error before any migration runs (ADR-0026 §1).

### Concurrency load

`make test-load` runs the deterministic load harness: 12 jobs against a fixed
4-slot cap with a fake model and real SQLite, asserting exactly-once terminal
transitions and an observed overlap never above the cap. It runs in CI. For a
host diagnostic against real Ollama, run
`sh scripts/load-concurrency.sh` (`LOAD_JOBS`, `LOAD_SLOTS`, `LOAD_MODEL`, and
`LOAD_JUDGE_MODEL` are overridable; `LOAD_KEEP=1` keeps the state). The report
is [docs/probes/concurrency-load.md](docs/probes/concurrency-load.md); the host
binary is diagnostic only (ADR-0126), the Core Pod is the supported runtime.

### Coverage floor

`make cover-check` (the `coverage` CI job) enforces conservative per-package
statement-coverage floors — starting with the security-critical packages
(`internal/airlock/paths`, `internal/gateway`, `internal/toolenvelope`,
`internal/internalapi`, `internal/mce/division`) and now including the
runtime surfaces (`internal/ui`, `internal/intake`, `internal/planning`, and
`internal/readmodel`) — because the whole-tree `make cover` number can hide a
regression in one weak package behind a strong one (`internal/gate` has no
statements and is intentionally absent). Floors ratchet upward: bump one when
coverage improves; lowering one belongs in the commit message. `make cover`
still reports the whole tree with no aggregate floor. `internal/ci` fails if a
floor names a package that does not exist.

## Per-phase budgets

Default `execution.phase_wall_time_budgets` are sized for 7–12 B models at
~0.7 temperature. A 27 B thinking-mode model on first call (cold load)
can take 2–3 min for `planning`, which will exceed the 300 s default.
If you see `context deadline exceeded` in `planning`, raise the budget in
your `config.yaml` (e.g. `planning: "600s"`) or use
[`config-probe.yaml`](config-probe.yaml), which already does this for a
single-model setup. Findings: [`docs/probes/m1-quality-probe.md`](docs/probes/m1-quality-probe.md).

## F4 policy knobs

`execution.policy` parameterizes adaptive judgment and verification
([ADR-0044](docs/adr/0044-compute-policy-seam.md)–[ADR-0048](docs/adr/0048-reduce-and-complete.md)):

| Key | Default | Effect |
|---|---|---|
| `compute_policy` | `default` | `adaptive` lowers N/reflection on easy or familiar tasks |
| `judge_mode` | `verifier` | `verifier` runs deterministic verifiers first and treats the LLM judge as an advisory tiebreaker; `llm` routes acceptance through the judge |
| `judge_count` | `1` | `>1` requires a majority (quorum) before accepting |
| `require_cross_family` | `true` | refuse a judge sharing the generator's model family |
| `heterogeneous_diversity` | `true` | cycle divergence candidates across personas |
| `max_diversity_rerolls` | `0` | opt-in: re-roll a below-`jaccard_floor` batch |
| `cost_aware` | `true` | a quality tie breaks toward the cheaper artifact |
| `novelty_reset` | `auto` | `auto` drops learned persona bias on a novel task class; `reset` always; `keep` never (M8-T9) |
| `self_refine` | `true` | repair-on-test-failure (M9-T1): a bounded self-refine of the best candidate on a failed cycle, re-verified; set `false` to disable |
| `max_self_refine_loops` | `1` | bounds self-refine attempts per job; `0` disables even when `self_refine` is true |

`personas.<role>.family` declares the model lineage (e.g. `gemma4`, `qwen`);
the cross-family rule compares it exactly. It defaults to the model name with
its tag stripped, but declare it when two tags share a lineage.

**Model residency.** Ollama must run with `OLLAMA_MAX_LOADED_MODELS=1` and
`OLLAMA_NUM_PARALLEL=1` (ARCHITECTURE §12.5). A cross-family judge *swaps* in
at the judgment phases rather than co-residing; `inference.keep_alive`
(default `5m`) bounds idle retention. Give `comparing`/`evaluating` budgets
room for a cold load. The probe reads `/api/ps` and fails a run with more than
one resident model.

## Running the daemon

```bash
make run          # equivalent to: go run ./cmd/athanor
```

Daemon flags: `-config config.yaml` · `-addr 127.0.0.1:7420` · `-state-dir state`. The HTTP surface binds **loopback only** (ARCHITECTURE §21.8); non-loopback addresses are rejected at startup. Check `http://127.0.0.1:7420/healthz` for `{status, version, uptime}`. The local web UI is at `http://127.0.0.1:7420/ui` (M6-T8: dashboard, approvals, projects/artifacts/corrections, watch). Boot order is fixed: config → logging → store → migrations → kill switch → engine → serve → recover active jobs; SIGINT/SIGTERM triggers graceful shutdown, and every start/stop is recorded in the append-only event log. Graceful shutdown stops active Job Pods and then **abandons** in-flight phases: state is committed after every transition and `Recover` resumes them on the next start ([ADR-0060](docs/adr/0060-shutdown-semantics.md)).

**No config file yet?** The daemon boots on built-in defaults and logs a notice — only *absence* falls back; a present-but-invalid `config.yaml` still fails loudly with a specific error. `config.example.yaml` in the repo root documents every option with its default value (a test enforces that the example always matches the built-in defaults, so copying it is a no-op starting point), and `athanor init` writes a marshaled default config for you.

## CLI (M1)

Client commands talk to a running daemon (default `http://127.0.0.1:7420`, override with `-addr`):

```bash
athanor project create -name demo -goal "..." [-criteria "a;b"] [-repo <dir>] [-test-command "go test ./..."] [-fixture-path <dir>] [-fixture-root <dir>] [-build-command "go build ./..."]
athanor models -config config.yaml [-qualification <file>]  # M9-T2: per-role inventory + routing proposal
athanor goal submit -project <id> -goal "..."
athanor goal decompose -project <id> -goal "..." [-criteria "a;b"]  # M6-T1: validated task DAG, no execution yet
athanor task reset -id <id>            # known-issues H8: unblock a stalled task (and its dependents)
athanor job watch -job <id>            # prints each phase transition, then the artifact
athanor artifacts -project <id>
athanor index -project <id> [-path <dir>]  # index the project's repository (M5-T8, ADR-0028)
athanor hitl list                      # M6-T4: pending HITL requests
athanor hitl approve -id <id> [-note "..."]   # resume the parked job
athanor hitl reject -id <id> [-note "..."]    # fail it
athanor hitl defer -id <id> -for 1h           # extend the pending window
athanor push -project <id> [-remote origin]   # M6-T5: file a HITL request to push the agent branch
athanor corrections -project <id>             # M6-T6: list CorrectionRecords
athanor reject -project <id> -category <c> -severity <s> -reason "..." -desired "..." [-artifact <id>] [-scope project|global]
athanor freeze                         # §22 kill switch; frozen state survives restarts
athanor unfreeze -reason "..."         # requires a reason; recorded in the event log
```

`execution.dag_decomposition: true` switches `goal submit` from the M1 single-task path to decompose-then-schedule over the M6-T2 dependency scheduler ([ADR-0033](docs/adr/0033-dependency-scheduler.md)); the default is off.

Code generation is language-aware ([ADR-0101](docs/adr/0101-language-aware-generation-and-fixtures.md)): the planner may emit `LANGUAGE:`, and repository detection (`go.mod`, `Cargo.toml`, `package.json`, `pyproject.toml`, …) plus the test command are the fallback. A `-fixture-path` must live under `-fixture-root` or the project repository; a fixture with no boundary is refused.

The full M1 walkthrough is [`docs/demo-m1.md`](docs/demo-m1.md) — it doubles as the Gate G1 demo script.

## M3-T7 quality probe

Measures the dialectical loop (N candidates + deterministic judgment) against a
single-shot baseline on local models. Code lives in `tools/bench/`; the
protocol is [`docs/probes/m3-t7-quality-probe.md`](docs/probes/m3-t7-quality-probe.md)
and the results skeleton is
[`docs/probes/m3-t7-quality-probe-results.md`](docs/probes/m3-t7-quality-probe-results.md).

Run `make build` first (the runner starts the daemon itself), then:

```bash
make probe-micro     # fast: 3 goals (text/document/code), both arms
make probe           # full: 10 goals, both arms (~3-5 h on a 9B model)
make probe-judge     # score the collected packets with gemma + granite
make probe-anchor    # F4-T4: score eval/anchor, report judge reliability + agreement
make probe-measure   # M9-T2b: reduce results + anchor into onboard measurements.json
make probe-report    # aggregate into results/report.md
```

Output lands under `tools/bench/results/` (gitignored); override with
`PROBE_OUT=/path`. The runner manages the daemon lifecycle, samples RSS/DB/disk
to `soak.csv`, bounds each job, and aborts on a wall-time / disk / consecutive-
error budget. Set `OLLAMA_MAX_LOADED_MODELS=1` and `OLLAMA_NUM_PARALLEL=1`, and
keep the machine awake on AC (no in-tree power guard until M7).

## Repository layout

| Path | Role |
|---|---|
| `cmd/athanor/` | daemon entry point + CLI client commands |
| `internal/` | real implementation packages (config, logging, store, power, llm, prompt, job, artifact, project, engine, control, api, server, gate, …) |
| `internal/engine/` | engine facade: lifecycle, `Run`/recovery, strategy capture, model selection, the LLM `call` gateway, and wiring |
| `internal/engine/phases/` | the seven §13.1 phase orchestrators and phase-local operations (verify, pod wiring, research, language, fixtures, repair loop) |
| `internal/engine/acceptance/` | pure §19 decisions: guard, reward/cost guards, rubric, verdict parsing/schema |
| `internal/engine/contextasm/` | prompt/context assembly: tiers, suppression, eviction ladder, pressure policy, window planner |
| `internal/engine/repair/` | pure repair policy: budget, candidate choice, targeted prompt, observation parsing |
| `internal/engine/jobstate/` | typed per-job `system_state` scratch and the canonical terminal clear |
| `migrations/` | embedded forward-only SQL migrations (`NNNN_description.sql`) |
| `spikes/` | **throwaway** validation code. Prove or kill an idea here, record findings under `docs/`, then implement properly in `internal/`. Spike code never gets imported by `internal/`. |
| `tools/bench/` | first-class benchmark/soak probe (`athanor-probe`): corpus loading, external scoring, report/leaderboard, memory scripts. A measurement tool, not a product surface. |
| `docs/adr/` | Architecture Decision Records |
| `docs/demo-m1.md` | Gate G1 demo script (executable walkthrough) |
| `docs/probes/` | quality-probe protocols and findings |

The engine layering is enforced by `internal/gate/gate_engine_layers_test.go`:
a subpackage may not import the engine root, `phases` is wired only by the
root, `acceptance`/`repair`/`contextasm`/`phases` may not touch the database
(`jobstate` is the only owner), and `phases` does not import `contextasm`.
See [ADR-0131](docs/adr/0131-engine-package-layering.md).

## Workflow conventions

- **Commits:** one per roadmap task, titled `M#-T#: <title>`; docs/infra changes use plain prefixes (`docs:`, `ci:`, `chore:`).
- **ADRs:** any decision future-you would ask "why did they do *that*?" about gets a short ADR in `docs/adr/NNNN-title.md` (context → decision → consequences).
- **Roadmap:** update the status table as milestones progress — it is the project's honest heartbeat.
- **Spikes:** timeboxed, with an explicit hypothesis. Findings land in `docs/`; the spike itself stays disposable.

## Install & headless

```bash
make jobpod-image                  # build the Job Pod base image (podman)
make core-image                    # build the Core Pod OCI image (ADR-0069)
sh scripts/install.sh               # install the binary; writes a default config
sh scripts/install.sh --service     # also install a systemd user unit / launchd agent
/usr/local/bin/athanor start        # doctor, then serve
```

On Linux the unit lands at `~/.config/systemd/user/athanor.service`
(`systemctl --user enable --now athanor`); on macOS the agent lands at
`~/Library/LaunchAgents/com.athanor.agent.plist`. The daemon binds loopback
only; for a remote host, reach the UI through SSH port forwarding
(`ssh -L 7420:127.0.0.1:7420 host`). Templates and the installer are pinned by
`internal/deploy`'s test. The container-native **Core Pod** shape has its own
guide: [`docs/deploy-core-pod.md`](docs/deploy-core-pod.md).

## Backups & restore

Scheduled backups run from `backup.schedule` (default `0 3 * * *`) and retain
`backup.max_local_backups` snapshots under `<state-dir>/backups/`. Force one
and restore offline with:

```bash
# Core Pod (the supported runtime) — snapshot inside the state volume:
./bin/athanor backup -container athanor-core -keep 10
podman cp athanor-core:/var/lib/athanor/state/backups/<snapshot>.db .
# stop the Core before restore; it holds the database open
podman stop athanor-core
./bin/athanor restore -container athanor-core -from ./<snapshot>.db -force

# Host development path (not the supported runtime):
./bin/athanor backup -state-dir state -keep 10
./bin/athanor restore -from state/backups/athanor-v0023-20260101T030000Z.db -force -state-dir state
```

Restore is an explicit, `-force`-gated file replacement; it also removes the
stale `-wal`/`-shm` files. The restore drill is covered by
`internal/backup`'s `TestSnapshotPruneRestore`.

## License

AGPL-3.0 — see [LICENSE](LICENSE).
