# Learning from real work

Athanor learns from grounded experience, not from its own opinion.

The loop is deliberately split so capture can start immediately and policy
changes stay reviewable:

```
task experience → deterministic lesson → proposed → (later) validated → applied
```

## What is captured

Every terminal job writes one `task_experiences` row. It records:

- the project, task, capability, and language;
- the outcome (`accepted_new`, `accepted_previous`, `rejected`, `failed`,
  `cancelled`);
- whether the result was accepted and whether the tests ran/passed;
- candidate count, repairs, reflection loops;
- tokens and wall time;
- model roles and the cognitive operations that ran;
- a failure class.

The row is derived from persisted state (job, task, project, evaluation,
strategy outcome, events). It is written after the strategy outcome and before
pod/scratch teardown, so it survives a completed or failed job.

## What is mined

`athanor learn -project <id>` groups experiences by capability/language and
emits a **project-scoped lesson** once a cohort has at least three samples:

```bash
./bin/athanor learn -project <project-id>
```

Example lesson:

```
capability:code/python: 5/8 accepted (63%), 5 tests passed; 1200 tokens and 45s per accepted task.
```

`athanor lessons -project <id>` lists the persisted lessons:

```bash
./bin/athanor lessons -project <project-id>
```

The API equivalents are `POST /learning/mine?project=<id>` and
`GET /lessons?project=<id>`.

## What a lesson is not

A lesson is **not** a policy change. It is a scoped, evidence-bearing
observation:

- `status` starts `proposed`;
- `samples` and `confidence` are recorded;
- the evidence JSON keeps the counts;
- re-mining upserts the same subject rather than creating duplicates;
- an existing `active` or `retired` status is preserved.

No prompt, model route, candidate count, or gate changes automatically. The
repertoire of techniques is code; learning selects when, where, and for whom to
use it. A later selection pass must validate a proposed lesson (replay, shadow,
or paired run) and a human must approve any global change.

## Why this order

- Capture first: without grounded records, a learning layer guesses.
- Deterministic mining: no model grading its own work.
- Project scope first: a single project’s data must not silently become a
  global rule.
- Proposed, not active: a lesson that changes behavior needs evidence and a
  reviewable decision.
- Upsert, not append: the same cohort does not accumulate contradictory
  duplicate lessons.

## Current limits

- The miner is deterministic and observational; it does not yet propose a
  specific policy delta (for example “use one candidate for this cohort”).
- There is no automatic nightly miner yet; run `athanor learn` explicitly.
- Global lessons, replay/shadow validation, canaries, and rollback are the next
  learning layer.
- Human edits and review ratings will be added to the experience record as the
  review surfaces mature; they are the strongest selection signal.
