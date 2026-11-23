# ADR 0144 — Capacity-limited concurrency

**Status:** Accepted · **Date:** 2026-11-20 · **Refs:** ADR-0072, ADR-0096,
ADR-0104, ADR-0124, ADR-0125; ARCHITECTURE §12.5, §24, §29;
`internal/capacity`, `internal/power`, `internal/operator`, `internal/engine`,
`internal/composition`

## Context

Athanor's first-use posture was deliberately single-slot: one job, one model
call, and one resident model (ADR-0072). ADR-0096 made `max_concurrent_jobs` a
real operator ceiling, but the power profile still throttled interactive use to
one job, and ADR-0124's capacity planner was used mainly to display a plan.
That is safe, but it makes hardware, model weights, and context size secondary
to an arbitrary default.

Real use has multiple projects, multiple goals in one project, and exploratory
goals that can run independent work at the same time. A machine with enough
RAM/VRAM for several models at useful context should be allowed to use it. The
limit should be the measured capacity, not a hard-coded 1 or 2.

## Decision

1. **Capacity is the authority.** `internal/capacity` computes the solo and
   swarm reports; admission is derived from the report. The report accounts for
   resident weights, KV bytes per token × context × sequences, Job Pod memory,
   disk headroom, and the host/VM reserve.

2. **The config fields are ceilings.** `limits.max_concurrent_jobs` and
   `limits.max_concurrent_llm_calls` accept `0` (use the capacity plan) or
   `1..100` (an explicit operator ceiling). A zero value with no measured plan
   falls back to one job. The ceiling never raises the plan.

3. **Power profiles do not silently throttle job count.** The power supervisor
   still pauses on battery/sleep and sets the CPU quota, and the operator's
   `Lite` and `Stopped` modes still throttle to one or zero. `Full` and `Deep`
   use the capacity ceiling. Interactive use is a resource policy, not a
   hidden single-slot cap.

4. **Residency is external but observable.** The number of resident Ollama
   models is bounded by the Ollama server (`OLLAMA_MAX_LOADED_MODELS`,
   `OLLAMA_NUM_PARALLEL`) and by memory. Athanor polls `/api/ps` and prefers an
   already-resident model on a near-tie in selection, so it does not cause a
   cold load or KV churn for no quality gain. It recommends server settings and
   never exceeds them. It cannot set a host Ollama's environment; that is an
   operator precondition, not a hidden cap.

5. **Admission is per model group.** The planner produces groups with a model,
   context, slot count, and resident bytes. A multi-model plan is preferred at
   equal slots and context, so the hardware budget is used for several resident
   models rather than one homogeneous group; admission reserves model memory
   and pod memory per group, and a job that cannot acquire a lease queues with a
   visible reason instead of being silently capped. Solo remains reserved for
   work that cannot fit a group.

6. **Qualification classifies, it does not hide.** Models are scored per
   capability. A model that passes no measured category is flagged unusable and
   removed from the cast, but stays visible with the reason. A weak model that
   passes at least one category remains available for that work and for manual
   selection; it is not auto-routed to hard, repo, or critical tasks.

7. **Fairness replaces the implicit single queue.** Multiple projects and goals
   share admission with weighted fair queuing and aging; a low-priority project
   cannot be starved by a saturated high-priority one.

## Consequences

- A 32 GiB machine can run a real mini-swarm of small tasks at useful context,
  and a larger host can use more models when the server and memory allow it.
- Concurrency is no longer a fixed default; an operator can still pin it with a
  ceiling of 1..100.
- The engine, capacity planner, UI, doctor, and benchmark share one vocabulary
  for "what can this machine do".
- Multi-model concurrency changes residency, latency, thermal behavior, and
  benchmark comparability. It needs a capacity probe before a release claim;
  the canonical benchmark arm stays single-slot for comparability.
- SQLite remains single-writer. Concurrency must be measured against write
  contention; it does not get a second database.
- Lite and Stopped remain explicit user modes; the power profile no longer
  provides an invisible one-job cap.

## Evidence (2026-11-22)

`make test-load` (12 jobs, fixed 4-slot cap, fake model, real SQLite, `-race`)
passes: every job is terminal exactly once, observed overlap peaks at 4, queue
p50/p95 158/313 ms. The host diagnostic (`scripts/load-concurrency.sh`, M2 Max
32 GiB, granite4.2:3b + gemma4:e4b-mlx) completed 4/4 jobs at 1 and 4 slots with
zero lock errors. Wall time was 67.1 s at one slot and 63.8 s at four: admission
wait disappeared (18.7/37.5 s → 1/1 ms), but throughput moved only ~5% because
`max_concurrent_llm_calls=1` serializes the model call. Per-job latency rose
(18.7 s → 52.9 s median) as jobs waited inside phases for the inference lane.

The measured guidance is therefore: `max_concurrent_jobs` is an overlap
ceiling, not a throughput multiplier. Throughput requires more inference
capacity or shorter calls; the Core Pod and mixed-write follow-ups are tracked
in `docs/probes/concurrency-load.md`. The capacity model itself (planning,
residency, leases, fairness) is unchanged by this evidence.

## Alternatives rejected

- Keep the single-slot default and expose a "swarm" switch: the switch still
  needs the same admission, residency, and fairness work, and it would keep an
  arbitrary limit as the default.
- Run one process per model: it duplicates the scheduler and state ownership
  for no isolation benefit in a local-first single-user system.
- Treat `OLLAMA_MAX_LOADED_MODELS` as a Core setting: the Core cannot change a
  host service's environment; pretending otherwise would hide a real limit.
