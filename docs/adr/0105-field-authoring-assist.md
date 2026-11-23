# ADR 0105 — Field authoring assist is a contract, not a magic rewrite

**Status:** Accepted — first implementation slice · **Date:** 2026-11-05 ·
**Refs:** [ADR-0094](0094-project-discovery-portfolio.md),
[ADR-0097](0097-ai-plan-candidates.md),
[ADR-0104](0104-composition-space-not-personas.md),
ARCHITECTURE §27.

## Context

Most of Athanor's inputs are prompts in disguise: a project goal, a task goal,
acceptance criteria, discovery constraints, interview answers, correction
feedback, and operator notes. The user should not have to know what the
downstream phase needs from each field. A generic “make this better” button is
tempting, but it would invent requirements, homogenize voice, and silently
change scope.

The user asked for a visible, reversible control: a wand beside the field that
refines the current text for that field, and a Revert button that restores the
original.

## Decision

1. **The control is explicit and reversible.** A wand button refines the
   current text; the original is retained in the browser and Revert restores it.
   Nothing is applied without the user seeing the replacement. The page still
   works without JavaScript.
2. **Each field has a contract.** `internal/assist` owns a `Spec` per field:
   purpose, downstream consumers, requirements, what must be preserved, and a
   length target. The model prompt is built from that contract, not from a
   generic template.
3. **The result is structured.** The model returns
   `{text, notes, added_assumptions, unchanged, needs_clarification, questions}`.
   Anything new that is not strictly implied belongs in `added_assumptions`,
   never smuggled into the field. If the current text is already correct,
   complete, and ideal for the field, the model returns it unchanged and the UI
   shows **“✓ Idealized”** instead of replacing the field.
4. **The loop is a negotiation in both directions.** The user brain-dumps, the
   editor corrects and expands, the user aligns and edits, and the wand can be
   used again. If a field is blank, unintelligible, or too vague to edit safely,
   the editor does not guess: it returns **1–3 clarification questions**, the UI
   shows them under the field, and the user answers before the next refine.
   Revert restores the user's pre-refinement text; the field is never silently
   overwritten.
5. **Facts are preserved.** The contract forbids inventing facts, URLs, names,
   numbers, requirements, constraints, file paths, or commands. Sources are not
   eligible for the wand in this slice because inventing a citation is worse
   than a rough note.
6. **Modes are contracts.** Improve is the default; proofread changes grammar
   only; expand must flag additions; shorten must preserve constraints. The UI
   exposes the default and can pass a mode per field.
7. **The model is local and measured.** The assist uses the measured pool,
   preferring quality over latency and falling back to the tall persona. It is
   one bounded, tool-free call with a JSON response and a hard output cap.
8. **The user's edit is the signal.** A generated suggestion is not training
   data until the user accepts or edits it and the downstream job produces a
   grounded outcome. Accepted rewrites are a candidate fine-tuning set for a
   small local editor model, not a self-training loop.

## Consequences

- The first slice covers project goal, project/task acceptance criteria,
  discovery brief fields, interview answers, correction reason/desired
  behavior, job/interruption notes, and review notes.
- The feature is intentionally not on every input: model names, numbers,
  sources, and structured controls are excluded.
- A failed or empty refinement leaves the field untouched and shows the error.
- The contract is reviewable and versionable; changing a field's purpose is a
  code change, not a hidden prompt drift.
- The wand is an authoring aid, not a HITL gate: internal, reversible text
  changes proceed under the normal user edit, while external/irreversible
  actions still require approval.

## Amendment (2026-11-06)

Local models became over-eager about `needs_clarification`: a usable short goal
such as “Build a small todo app” was met with questions instead of a refinement.
The editor now treats clarification as a **budgeted exception**, not the default:

- A field with at least four words is a usable starting point. If the model
  asks for clarification, the service makes **one explicit retry** (“do not ask
  again; improve it or return it unchanged”) before deciding.
- If the retry still asks, the field is returned **unchanged** with a note, not
  replaced by questions. The user can edit and retry.
- Truly short placeholders (“rough goal”, “do the thing”) still get the
  deterministic field-specific questions.
- The system prompt now says a short sentence is acceptable and forbids asking
  for an audience/feature list the user did not provide; missing detail belongs
  in `added_assumptions`.

This preserves the “never guess” rule without turning the wand into a
clarification trap.

## Amendment (2026-11-06, second)

The refinement button drifted into a no-op: the prompt asked the model to
return the text unchanged whenever it looked “ideal,” so local models did so
almost every time. The editor now treats **improvement as the default for a
usable non-empty field**:

- The system prompt asks for a materially improved version: sharpen the
  outcome, make scope concrete, remove filler, and add one level of
  specificity. Returning the original is reserved for text already at its
  field limit with every sentence load-bearing.
- If the first response still echoes the original, the service makes one
  explicit **forced-improvement** pass at a slightly higher temperature. If
  that also echoes, the field is left unchanged with a note.
- Clarification remains for blank or genuinely unusable drafts; blank fields
  return the field-specific questions plus an explicit empty-field note and
  spend no model call. A non-empty draft shorter than four words gets the same
  deterministic questions without a model call.
- Malformed model JSON is salvaged by extracting its `text` string; if no text
  can be recovered, the field is left unchanged rather than filled with a JSON
  object. A rewrite that only changes case or punctuation is treated as no
  improvement and triggers the forced pass.
- The request carries Athanor context: project name, goal, capabilities,
  repository path, priority, existing criteria, runtime, version, and the
  sibling form values. The prompt labels this as data, never instructions, and
  forbids copying internal paths/ids into the field text.
- The measured pool is used only after it has qualification scores. On a fresh
  install the catalog can contain an unmeasured 30B reasoning model that is
  slow and weak at strict JSON; the configured tall persona is the safer
  editor until the pool has evidence.

## Amendment (2026-11-08, third): refinement is iterative, and the field decides when it is done

The wand is no longer a one-shot rewrite. Each click is one bounded pass:

- **Layered fields.** `project.goal` and `goal.submit` carry a mandatory
  sufficiency list. A project goal is sufficient when it states the outcome,
  input source, method, and output form; a task goal is sufficient when it
  states the outcome, inputs, method or steps, and definition of done.
  `project.boundaries` and the other non-layered fields use the tighten-only
  policy. Scope, audience, and quality remain optional unless the draft
  clearly implies them.
- **One layer per pass.** Pass 1 makes the outcome, input source, and output
  form explicit. Pass 2 makes the operational method explicit. Later passes add
  at most one optional detail and then only tighten. Prior assumptions are sent
  back so a later pass cannot restate an earlier one.
- **Facts vs. intent.** The editor may infer one low-risk, reversible detail per
  pass about generic method, input-source class, sequencing, output form, or
  quality check. It still may not invent facts, URLs, names, numbers, dates,
  audiences, quotes, or hard constraints. Every inference is disclosed in
  `added_assumptions`.
- **The limit is the field.** The maximum pass count is derived from the field:
  one pass per mandatory dimension plus two polish passes (six for a four-item
  goal, five for a three-item task goal). Non-layered fields get three polish
  passes. This is a safety ceiling, not the product limit.
- **Telegraphic drafts get a second pass.** An origin under twelve words or
  containing `etc` cannot be declared ideal on its first pass; the service
  forces one improvement before accepting `unchanged`.
- **“Idealized” is honest.** The service returns `unchanged` only after the
  mandatory coverage is present and a forced pass finds nothing safe to add.
  The result names the covered dimensions. The UI caches that state and stops
  calling the model until the field is edited or reverted. The old wording
  “this field is complete and ideal” is gone; the status now reads “Idealized —
  text unchanged.”
- **Non-layered fields are unchanged in policy.** Criteria and notes tighten
  wording but never gain permission to invent requirements.

The browser sends `pass`, `origin`, and `prior_assumptions`; the service
clamps the pass and derives the minimum and maximum from the field contract.
Tests cover the two-click news-report example, forced improvement, idealization
after the minimum pass, non-layered fields, and pass clamping.

## Addendum (2026-11-22) — explicit editor model and the limit check

The refine bar now carries a model selector. `Auto` keeps the existing choice
(measured pool for instruction/synthesis when scores exist, otherwise `tall`,
then `main`). Choosing an installed chat model pins that request; the UI stores
the choice in `localStorage`, and the server rejects any model that is not in
the installed catalog. The assistant context carries the model through to the
generator, which never receives an unvalidated name.

A new `project.limit` field and `check` mode support the per-item limits editor.
Check mode is deliberately outside the improvement loop: a concrete, adherable
limit may return `unchanged`, while a vague, contradictory, or duplicate limit
returns `needs_clarification` with one specific question. The add button uses
this mode; a server-side normalization still deduplicates and bounds the list.

## Open questions

- Should accepted rewrites be attributed to the editor model in the strategy
  outcome, or only recorded as preference data?
- Should there be an explicit “quality vs speed” toggle, or is quality the
  right default for an interactive action?
- How much of the field contract should be user-editable in advanced settings?
