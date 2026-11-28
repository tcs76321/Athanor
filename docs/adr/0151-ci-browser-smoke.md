# ADR 0151 — Browser smoke is CI-only and targets the Core Pod

**Status:** accepted · **Date:** 2026-11-27 · **Refs:** ADR-0039 (local web UI),
ADR-0078 (Core Pod only runtime), ADR-0095 (first-class GUI); `e2e/`,
`scripts/e2e-core.sh`, `.github/workflows/ci.yml`

## Context

The UI has broad `httptest` coverage, but that exercises handlers, templates,
and the read model — not a browser. The 0.0.0 bar includes a first-use flow an
operator can complete in the browser. A template or asset regression can pass
every Go test and still leave a dead button or a form that cannot submit.

Adding a browser test must not put Node or Playwright into the product's
runtime or Go dependency set. The supported runtime is the Core Pod, so a
smoke test against a host binary would miss container-specific wiring.

## Decision

1. **Playwright is a CI-only test surface.** `e2e/` contains a pinned
   `@playwright/test` dev dependency; no production binary imports it and
   `go.mod` is unchanged. Node exists only in CI and on a developer machine.

2. **The smoke targets the Core Pod.** `scripts/e2e-core.sh` boots the built
   Core image through the same `athanor start` path as `core-smoke`, waits for
   `/ui/welcome`, and points Playwright at it. It does not require Ollama or a
   Job Pod.

3. **The first flow is truthful intake.** The spec asserts that the welcome
   page renders, the guided project form has a `goal` field, and the retired
   `archetype` and `test_command` fields are absent (ADR-0093).

4. **The CI job is non-blocking until it has one green run on `main`.**
   `continue-on-error: true` is the grace period; removing it is a one-line
   promotion once the job is stable. The job still runs on every push/PR so a
   regression is visible.

5. **The browser test is not a release gate by itself.** It is a smoke, not a
   full end-to-end suite. Live model, Job Pod, and review flows remain the
   demo/soak evidence.

## Consequences

- CI gains a Node/Chromium job and a small `package.json`; the product remains
  Go-only.
- A browser-level regression in the first-use path fails (or is visibly red)
  instead of hiding behind handler tests.
- The job can be promoted to required without changing the test or the
  runtime.
- Adding more browser flows is additive and does not change the product
  dependency policy.
