# ADR 0156 — Engine-routed chat, never model-executed actions

**Status:** accepted · **Date:** 2026-11-28 · **Refs:** ADR-0080
(engine-executed tools), ADR-0113 (read-only observation), ADR-0137
(untrusted content), ADR-0152 (interactive budget); `internal/chat`,
`internal/ui/chat.go`, `migrations/0062_chat.sql`

## Context

Athanor is project-first, not chat-first, but operators still need a
conversational surface for the daily loop: ask what a project is doing, why a
job failed, what an artifact says, and what the repository contains. The
obvious implementation — give the model a tool schema and let it call
`read_file`, `search`, `fetch`, and `start_job` — would erase the property that
makes the engine trustworthy: **the model cannot act**. ADR-0080 established
engine-executed tools for jobs; chat needs the same boundary, not an exception.

A second problem is local-model reliability. Structured action envelopes and
function-calling are the least reliable output shape on small local models; a
malformed envelope can block a conversation or, worse, be repaired into an
unintended action. Chat should not depend on the model producing a control
protocol.

## Decision

1. **Chat is engine-routed.** A deterministic router maps the message (or an
   explicit slash command) to one closed intent. The model never receives a
   tool schema, never emits tool calls, and never chooses an operation. A gate
   test proves `internal/chat` imports no execution surface and that
   `llm.Request` has no tool/function field.

2. **The engine gathers the evidence before the model writes.** Each intent has
   a fixed read plan: project/task/artifact/job records, job events,
   repository-relative file reads through the airlock path library, or a
   bounded repository search. The sources are numbered `S1…Sn` and rendered as
   data, not instructions. The model cites them as `[S1]`; the engine stores
   only citations that resolve to its own source list.

3. **Scopes are explicit.** `global` reads across projects and cannot write;
   `workshop` is the limited-write global surface (project creation by
   explicit `/new <goal>`, future recipe proposals); `project` is bound to
   exactly one project. A conversation cannot change scope or project after
   creation. The first slice is read-only except for two typed commands: the
   Workshop's `/new <goal>` and the project's `/run <goal>`. Both are explicit
   user commands, never model proposals; `/run` checks the freeze state and
   then creates the goal/task/job through the same first-use path the UI uses.
   Every other mutating intent returns an honest "not available" answer.

4. **The model is optional.** Help, a failed read/search, an empty result, and
   an unavailable action are engine-only replies. A model failure leaves the
   user message durable and returns an error; it never fabricates an answer.

5. **The turn is durable.** Migration 0062 adds `conversations`,
   `chat_messages`, `chat_sources`, and `chat_citations`. The user message is
   appended before the model call, sources/citations are stored with the
   assistant message, and timestamps use a fixed-width layout so text ordering
   is chronological.

6. **Surfaces share one service.** The UI uses `internal/chat` directly; the
   CLI uses `POST /chat/messages`; both get the same route, evidence, and
   citation behavior. `GET /chat/conversations` and
   `GET /chat/conversations/{id}` are read-only.

7. **Commands are explicit.** `/status`, `/jobs`, `/job <id>`,
   `/artifact <id>`, `/fetch <url>`, `/help`, project-only `/read <path>` and
   `/search <text>`, project-only `/run <goal>` and `/plan`, `/review`,
   `/recipe`, `/approve`, and Workshop-only `/new <goal>` are the first slice.
   `/approve` lists pending HITL requests and approves one only by explicit id;
   rejection remains in the Inbox.

8. **Static web is the first ladder rung.** `/fetch` runs through the §21.5
   gateway Client and Reader Mode exactly as a research task does: allowlist,
   DNS pinning, rate limits, header sanitization, response cap, and the
   injection scanner. Chat never opens a socket itself. The adapter lives in
   `cmd/`, so the chat package imports no HTTP client and Gate G1's outbound
   rule still holds. JS-rendered extraction is a later rung.

## Consequences

- Chat cannot autonomously browse, read arbitrary files, run jobs, or change a
  project. The operator drives action with a command or a later confirmation
  card; the model only explains and summarizes.
- The model cannot be prompt-injected into an action from a source document,
  because source text is data and no action protocol exists.
- Chat works on local models that cannot produce reliable JSON or function
  calls: the only model output is prose with source markers.
- The first slice is less capable than a tool-calling agent by design. Static
  web is available through the gateway; a project `/run` creates and enqueues
  a job through the normal first-use path, and the freeze gate still applies.
  JS-rendered extraction, planning/review/recipe actions, and autonomous
  mutations arrive only behind the gateway/browser ladder and the engine's
  confirmation/HITL gate.
- Every answer is auditable: the route, sources, model, tokens, and validated
  citations are persisted.
