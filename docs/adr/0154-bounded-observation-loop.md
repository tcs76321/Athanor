# ADR 0154 — Bounded read-only observation loop

**Status:** accepted · **Date:** 2026-11-27 · **Refs:** ADR-0113 (single-file
observation), ADR-0153 (durable step ledger), ADR-0080 (engine-executed tools);
`internal/engine/phases/observe.go`, `internal/config`

## Context

ADR-0113 lets a code repair ask for **one** repository file before rewriting.
That is deliberately narrow, but a real failure often spans a module and its
test: the model inspects one file, guesses at the other, and repairs the wrong
thing. The engine already executes reads itself and the model never receives a
write/exec surface, so a small bounded extension is safe.

A general tool loop is not yet justified: write/exec tools, list/search, and
their capability scopes need the policy layer. The observation path can gain
more context without crossing that line.

## Decision

1. **One file per turn, up to a configured bound.** The model replies with one
   `{"read_file":"path"}` or `{"read_file":null}`. The engine executes the read,
   records it in the notebook, and asks again until null or the budget.
2. **`execution.policy.observation_steps` is the bound.** Default **1** keeps
   the existing single-read behavior and cost. `0` disables reads; `2..8` is
   the bounded loop. The engine clamps and config validation rejects outside
   0–8.
3. **Only `read_file` is allowed.** No write, execute, list, search, or network
   tool is reachable from this loop. The tool envelope still gates every read.
4. **Duplicate and redundant requests stop the loop.** A repeated path, an
   empty path, or an unparsed response is audited and ends the loop rather than
   spending more calls.
5. **Every read is a durable step.** The step key is derived from the path; a
   completed read is reused from its result on resume instead of asking the pod
   again. A failed read is audited and ends the attempt.
6. **Best-effort, never a job failure.** The observation loop is context
   gathering. A model/read/ledger failure is audited and the repair proceeds
   with whatever context it has.

## Consequences

- The default install is unchanged in cost and behavior.
- An operator can opt into 2–8 reads for hard code repairs; each step is
  visible in the notebook/audit and bounded by the prompt.
- The loop is the first real engine-mediated tool loop, but remains read-only;
  write/exec/list/search and the shadow runner remain later slices.
- A long loop adds model calls; the bound and duplicate guard are the cost
  control.
