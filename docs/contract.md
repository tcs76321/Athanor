# Task contracts

A **Task Contract** is the complete, approved statement of what one piece of
work may do. It is the answer to “show me what you are going to do and what you
will touch before you start.”

A contract names:

- the goal and deliverables;
- the workspace (new repository or existing repository), language, and test
  command;
- the toolchains and pinned packages;
- the network hosts and methods;
- the commands the engine may run;
- external actions such as `git_push`;
- the token/wall-time budget;
- the acceptance checks;
- the approvals recorded against a content hash.

A job with a contract cannot start until every required scope is approved.
Approvals bind to the contract hash: changing the contract invalidates the
affected approvals and asks again.

## Create a greenfield repository

```bash
./bin/athanor project create \
  -new -language python \
  -repo "$HOME/athanor/repos/topic-radar" \
  -goal "Build a self-hosted Topic Radar: read RSS feeds, deduplicate items, produce a cited daily brief, and expose a JSON API with tests."
```

`-new` creates the directory, initializes Git on `main`, writes a deterministic
Python scaffold (`pyproject.toml`, package, smoke test, README, `.gitignore`),
and commits the baseline. The project therefore has a real test command before
its first job.

## Fresh-project flow

Use `-guided` so project creation stops before the first job. A guided
repo-backed project drafts a contract automatically from its goal, repository,
capabilities, detected test command, and declared sources. Review and approve
it in the browser (`/ui/contracts`) or the CLI:

```bash
./bin/athanor project create -new -guided -language python \
  -repo "$HOME/athanor/repos/topic-radar" \
  -goal "Build a self-hosted Topic Radar with cited daily briefs and tests."
# prints the project id

./bin/athanor contracts -project <project-id>
./bin/athanor contract pending -id <contract-id>
./bin/athanor contract approve -id <contract-id> -scope plan
# approve each remaining scope

# only now does the first task start:
./bin/athanor goal submit -project <project-id> \
  -goal "Scaffold the package, the feed parser, and the cited brief with tests."
```

`goal submit` reaches `StartTaskJob`, which refuses until the project-level
contract has no pending scopes. A task-specific contract takes precedence over
the project-level one. To replace the draft with a hand-written one, use
`athanor contract create -file contract.yaml`; the newest contract for the
project is the gate.

## Write a contract

```yaml
# contract.yaml
project_id: <project-id>
task_id: <task-id>            # optional; a project-level contract applies to all tasks
goal: "Build Topic Radar"
workspace:
  mode: new
  path: /Users/me/athanor/repos/topic-radar
  language: python
  test_command: pytest -q
deliverables:
  - path: src/topic_radar/
    kind: code
  - path: tests/
    kind: tests
  - path: README.md
    kind: document
network:
  hosts:
    - host: hnrss.org
      methods: [GET]
      purpose: feed
    - host: docs.python.org
      methods: [GET]
      purpose: docs
  credentials: none
environment:
  toolchains: [python]
  packages:
    - name: feedparser
      version: 6.0.11
      registry: pypi
commands:
  - argv: [pytest, -q]
  - argv: [ruff, check, .]
actions:
  - type: git_push
    approval: required
budget:
  tokens: 200000
  wall: 2h
acceptance:
  - pytest exits 0
  - a recorded feed produces a cited brief
```

The closed sets are deliberate: workspace modes are `new|existing`; languages
are the prompt-language set; package registries are `pypi|npm|go|crates|maven|
rubygems|packagist|apt|dnf|apk`; network methods are `GET`; external actions
are `git_push|pr|deploy|publish`; credentials must be `none` until a credential
broker lands.

Unknown keys are rejected. Packages live under `environment.packages`; a typo
or a top-level `packages` field fails the parse instead of being silently
dropped from the contract hash and its approval scopes.

## Record and approve it

```bash
./bin/athanor contract create -file contract.yaml
./bin/athanor contracts -project <project-id>
./bin/athanor contract get -id <contract-id>
./bin/athanor contract pending -id <contract-id>

./bin/athanor contract approve -id <contract-id> -scope plan -note "reviewed the scope"
./bin/athanor contract approve -id <contract-id> -scope network:hnrss.org -note "feed is public"
./bin/athanor contract approve -id <contract-id> -scope command:pytest -q -note "real test command"
```

Approval scopes are:

- `plan`
- `network:<host>`
- `package:<name>@<version>`
- `command:<argv joined by spaces>`
- `action:<type>`

The CLI prints the pending scopes. When the list is empty the contract is fully
approved. `contract events` shows the append-only audit trail.

## Enforcement

`StartTaskJob` looks up the newest contract for the task, then for the project.
If the contract still has pending scopes, the job is refused with the pending
list and nothing is enqueued. A project or task without a contract keeps the
existing behavior; the contract is opt-in.

The contract is data. It does not execute anything; it is the manifest the
engine and the human approval surface read.

## Current limits

- The engine enforces the **contract gate** at job start and at
  `env setup`. Per-operation enforcement of individual network calls and
  command executions is the next step; today the contract is the approved
  plan and the existing gateway/envelope checks still apply.
- The UI page at `/ui/contracts` lists contracts and lets the operator approve
  or reject each pending scope; the CLI remains the scripting surface.
- A contract can be created for a project or a specific task. A project-level
  contract is the fallback for tasks without their own.
- Learning records are captured per terminal job (`task_experiences`). Lesson
  mining and the morning learning digest follow the capture substrate.
