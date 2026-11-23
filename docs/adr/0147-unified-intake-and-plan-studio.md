# ADR-0147 — Unified intake, composable directions, and the Plan Studio

**Status:** accepted · **Date:** 2026-11-22 · **Refs:**
[ADR-0132](0132-project-intake-one-intent.md),
[ADR-0134](0134-project-cycles-and-blocks.md),
[ADR-0097](0097-ai-plan-candidates.md).

## Context

Project creation had two competing front doors: a conversation that produced a
frame and a cycle graph, and a guided form that produced directions and plans.
The guided intake also hid the other plan candidates after selection, offered no
editing or revision history, and treated every discovery option as an
alternative for one plan. Operators reasonably asked to "do all" directions,
and could not tell which parts of the first project were MVP work versus later
bets.

## Decision

1. **One intake is canonical.** A project is created from one goal and optional
   context (name, repository, limits, sources). The guided intake is the primary
   route; the conversation remains an optional goal-shaping helper, not a
   second project type.
2. **Directions have a horizon.** Discovery produces 4–6 first-slice directions
   and explicitly separates `initial` MVP directions from `later` bets. The
   operator selects one lead direction and may compose up to two companions;
   the rest can be queued in a project backlog for a future cycle. A direction
   is not silently folded into the first plan.
3. **Plan Studio is the approval surface.** All generated plans remain visible.
   The operator can edit plan fields and tasks, use per-field Refine, ask a
   bounded plan editor to propose a revision, inspect revision history, and
   approve a specific revision. The editor cannot execute tools or start work.
4. **Project intent is editable from the studio.** Goal, name, repository,
   limits, and sources are available in a drawer. Changing goal, limits, or
   sources invalidates directions and plans and requires regeneration.
5. **Refinement controls are part of the field header.** They are never
   absolutely positioned over the input. Auto shows the resolved editing model
   and why it was chosen.
6. **Sources are rows, not a textarea.** Each row is a validated http(s) URL or
   a safe relative local source path. Global allowlist and active project grants
   both count as allowed.

## Consequences

- The old conversation path is no longer the primary `+ New project` action.
- New migrations add direction horizons, a project backlog, and immutable plan
  revisions.
- The plan editor adds model calls; they are bounded, cancelable, and never
  external.
- Existing candidates are backfilled as system revisions, so old sessions stay
  approvable.
