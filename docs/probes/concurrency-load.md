# Concurrency load evidence (ADR-0144)

**Date:** 2026-11-22 · **Status:** host diagnostic + deterministic harness ·
**Scope:** `limits.max_concurrent_jobs` admission, queue latency, SQLite write
contention, exactly-once terminal transitions.

This is the evidence the capacity-limited concurrency decision was missing. It
is deliberately reported in two tiers because they answer different questions:

1. a deterministic in-process harness (fake model, real SQLite, `-race`) that
   proves the admission/queue invariants and runs in CI;
2. a host-binary diagnostic against real Ollama that shows what concurrency
   actually buys on one machine with serialized inference.

The host binary is a development tool (ADR-0126). These numbers are diagnostic,
not a headline benchmark; the Core Pod remains the supported runtime.

## Hypotheses

- `max_concurrent_jobs=N` admits up to N jobs, queues the rest, and never
  observes more than N running.
- Each job reaches exactly one terminal state and emits exactly one terminal
  transition event.
- SQLite's single writer does not produce `database is locked` under this load.
- With `max_concurrent_llm_calls=1`, concurrency overlaps non-inference phases
  but does **not** multiply throughput; it moves waiting into the job.

## Tier 1 — deterministic harness

Command: `make test-load` (sets `ATHANOR_RUN_LOADTEST=1`, runs with `-race`).

- 12 jobs, fixed 4-slot cap, fake Ollama, real SQLite, 1 candidate.
- Invariants asserted: every job terminal, exactly one terminal transition per
  job, observed overlap never above 4.
- Result: **PASS**. Wall **441 ms**, queue p50/p95 **158/313 ms**, run p50/p95
  **124/134 ms**, observed peak **4**.

The peak of 4 and the exactly-once checks are the load-bearing assertions. The
timings are logged, not asserted, so CI hardware does not make the test flaky.

## Tier 2 — host diagnostic with real inference

Hardware: Apple M2 Max, 32 GiB, macOS 27.2.1. Ollama 0.40.17.
Generator `granite4.2:3b` (2 GiB); cross-family judge `gemma4:e4b-mlx` (8 GiB).
Text projects, one candidate, `max_concurrent_llm_calls=1`.
Script: `sh scripts/load-concurrency.sh` (`LOAD_KEEP=1` keeps the state).

| Run | Jobs | Slots | Completed | Failed | Wall | Queue p50/p95 | Run p50/p95 | Peak overlap | Lock errors |
|---|---|---|---|---|---|---|---|---|---|
| single slot | 4 | 1 | 4 | 0 | 67.1 s | 18.7/37.5 s | 18.7/18.8 s | 1 | 0 |
| four slots | 4 | 4 | 4 | 0 | 63.8 s | 1/1 ms | 52.9/61.9 s | 3 | 0 |

Every job completed; no `database is locked` in the Core logs; the single
writer held. The four-slot run started all four jobs immediately (queue ≈ 1 ms)
and observed three overlapping, which is within the cap.

### Interpretation

- **Admission and queueing work.** A single slot serializes jobs at the queue
  (18.7–37.5 s wait). Four slots remove that wait.
- **Throughput barely moved: 67.1 s → 63.8 s (≈5%).** The dominant phase is the
  model call, and `max_concurrent_llm_calls=1` serializes it. Concurrency
  overlaps evaluation, persistence, and teardown, not inference.
- **Per-job latency rose at four slots (18.7 s → 52.9 s median).** The job now
  waits inside phases for the shared inference lane. This is expected; the
  queue metric alone would hide it.
- **No write contention appeared.** Four concurrent jobs did not produce a
  lock error in this workload. A heavier multi-project write mix is the next
  probe, not a claim from this run.

The honest operator guidance is: `max_concurrent_jobs` is an **overlap ceiling**,
not a throughput multiplier. On a single inference lane, raising it improves
admission latency but can worsen per-job latency. Throughput requires more
inference capacity (another model/lane) or shorter calls, not a higher job
count alone.

## Limitations

- Host binary, one model pair, four jobs, one text workload.
- One resident generator + one judge; no multi-model resident plan.
- No CPU/GPU thermal or RSS sampling in this run; the soak harness covers that.
- The Core Pod concurrency run, and a workload with several Job Pods, remain
  the supported-runtime follow-up.

## Follow-ups

1. Run the same script inside the Core Pod with a state volume and record
   RSS/WAL growth.
2. Add a per-model call-lease readout to the evidence so "inference lane
   saturation" is visible, not inferred from wall time.
3. Exercise a mixed write workload (several projects, code jobs with artifacts)
   and watch `database is locked` and write wait.
4. Reflect the overlap-ceiling guidance in the UI/settings copy.
