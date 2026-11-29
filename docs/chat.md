# Chat

Athanor's chat is **engine-routed**. The model writes prose; it never receives
a tool schema, never emits a tool call, and never chooses an operation. This is
the ADR-0156 boundary: a conversation is a sequence of questions and explicit
commands, not a model-driven tool loop.

## Scopes

| Scope | Entry point | Can write? |
|---|---|---|
| **Global read** | `/ui/chat` | No |
| **Workshop** | `/ui/workshop` | `/new <goal>` only |
| **Project** | `/ui/projects/{id}/chat` | `/run <goal>` only |

A conversation cannot change scope or project after it is created. The read-only
global scope can answer across projects; the Workshop is the limited global
write surface; project chat is bound to one project.

## Commands

```
/status                 /jobs                    /job <id>
/artifact <id>          /fetch <url>             /help
/read <path>            /search <text>           /run <goal>
/plan                   /review                  /recipe
/approve [<id>]         /browse <url>            /new <goal>
@file:<path>  @artifact:<id>  @job:<id>  @source:<url>
```

- `/read`, `/search`, and `/run` are project-only.
- `/new` is Workshop-only and creates a project from the goal.
- `/run` starts a job immediately through the same first-use path the UI uses,
  and refuses when Athanor is frozen.
- `/fetch` is the static web rung: the §21.5 gateway + Reader Mode, with the
  allowlist, DNS pinning, rate limits, header sanitization, response cap, and
  injection scanner. Chat never opens a socket itself.
- `/browse` is the JS-rendered rung: the isolated Browser Pod runner over the
  private `network.sock` proxy, with the configured network allowlist. It is
  available only when `ATHANOR_BROWSER_IMAGE` is configured.
- `/plan` shows the current task plan; `/review` shows the review queue;
  `/recipe` shows the pinned recipe or approved versions; `/approve` lists
  pending HITL requests and approves one only by explicit id. All are
  engine-routed.

Natural-language messages are routed to a closed read intent (`answer`,
`status`, `explain_failure`, artifact/job read). If the route is ambiguous, the
engine asks for a command rather than guessing.

## Citations

The engine numbers the evidence it retrieved (`[S1]`, `[S2]`, …) and gives that
list to the model. The model may only cite those labels. The engine stores the
source list and the validated citations with the assistant message; the thread
shows them in a collapsible source panel.

## What is stored

Migration 0062 adds `conversations`, `chat_messages`, `chat_sources`, and
`chat_citations`. The user message is appended before the model call, so a
model failure never erases the question. Source and citation rows are attached
to the assistant message.

## CLI

```bash
./bin/athanor chat -message "What is this project trying to do?" -project <id>
./bin/athanor chat -scope workshop -message "/new Build a tiny CLI"
./bin/athanor chat -project <id> -message "/run Add a health endpoint with a test"
./bin/athanor chat -project <id> -conversation <id> -message "Why did that fail?"
```

`-json` prints the raw response. The CLI uses the same `/chat/messages` route as
the browser.

## Limits

- No model-proposed actions. The only writes are explicit `/new` and `/run`.
- No autonomous browsing or JS-rendered pages yet; `/fetch` is static.
- No planning, review, recipe, or approval commands from chat yet.
- A `/run` starts a normal job; it does not wait for the job to finish.
