# Capability recipes

Athanor ships one pre-approved pod: **Python plus the basics** (the existing
`deploy/jobpod.Containerfile`: Python 3.12, pip, pytest, ruff, git,
build-essential, non-root). Every other technology is a **recipe**, not a
plugin.

A recipe is a standard OCI image plus a typed manifest. It carries no Athanor
code and cannot grant tools, network, credentials, or a plugin API. This is
ADR-0157.

## The three-key gate

1. **Engine** — validates the manifest, official-source policy, pins,
   signatures/digests, SBOM, CVE/license results, and forge tests. A
   deterministic failure cannot be overridden.
2. **Model** — reads the evidence and writes a cited, structured review
   (`recommend`, `caution`, `reject`). It is advisory and can never approve.
3. **User** — records a **build** consent and, after the forge produces the
   SBOM and image digest, a separate **use** consent. Every decision is bound
   to the evidence and review hashes.

## Manifest

```yaml
id: python-base
version: "3.12.7"
technology: python
base: python:3.12-slim@sha256:...
sources:
  - url: https://python.org/downloads/release/python-3127/
    sha256: sha256:...
install:
  method: pip
  packages:
    - name: pytest
      version: 8.3.3
      source: https://pypi.org/project/pytest/
commands:
  test: ["pytest", "-q"]
  run: ["python", "-V"]
```

The closed install-method set is `apt`, `dnf`, `apk`, `pip`, `npm`, `nuget`,
`cargo`, and `tarball`. There is no `script` method, so `curl | sh` cannot be
expressed; a tarball must carry a `sha256:` digest. Brew is a macOS host
installer and is not a pod method.

The default source policy is an official allowlist (vendor sites and package
registries) with a label-boundary match: `evilpython.org` is not
`python.org`. Production code must not use the test-only `AllowAnyHTTPS` path.

## Lifecycle

```text
need detected
  → proposal (manifest + evidence + cited review)
  → build consent (the user)
  → forge build + tests + SBOM + signature + digest
  → use consent (the user)
  → pin to projects
  → update / revoke (same gates)
```

The ledger is durable in migration 0063: `recipe_versions`, `recipe_consents`,
and append-only `recipe_events`. A consent whose hashes do not match the stored
evidence is rejected. A use consent is impossible before a successful build
and an approved manifest (SBOM + image digest).

## CLI

```bash
# Record a proposal (the forge will eventually create this automatically)
./bin/athanor recipe propose -manifest recipe.yaml -evidence evidence.json -review review.json

./bin/athanor recipes
./bin/athanor recipe get -id python-base -version 3.12.7

# The user's first key
./bin/athanor recipe approve -id python-base -version 3.12.7 -stage build -note "reviewed"

# Record the forge result
./bin/athanor recipe build -id python-base -version 3.12.7 -sbom sbom.json -digest sha256:...

# The user's second key
./bin/athanor recipe approve -id python-base -version 3.12.7 -stage use -note "approved for projects"

./bin/athanor recipe reject -id ... -version ...
./bin/athanor recipe revoke -id ... -version ... -reason "CVE-..."
```

The CLI reads the stored evidence/review hashes when it records a decision, so
an approval cannot be silently rebound to different evidence.

## API

- `GET /recipes?status=&limit=`
- `GET /recipes/{id}/{version}`
- `POST /recipes` — proposal
- `POST /recipes/{id}/{version}/decision` — build/use approval or rejection
- `POST /recipes/{id}/{version}/build` — SBOM + image digest
- `POST /recipes/{id}/{version}/revoke`

There is deliberately **no install route**. Installation and the forge build
executor are later, separately gated work.

## UI

`/ui/recipes` lists versions. `/ui/recipes/{id}/{version}` shows the manifest,
the cited model review, the evidence bundle, the evidence/review hashes, the
consent history, and the audit trail. It offers build approval, use approval,
rejection, and revocation forms — never an install control.

## Pinning to a project

After a recipe is approved, pin it to a project:

```bash
./bin/athanor recipe pin -project <id> -id python-base -version 3.12.7
./bin/athanor recipe pinned -project <id>
./bin/athanor recipe unpin -project <id>
```

The pin is the only execution bridge. It stores `Image@Digest`; the Job Pod
lifecycle uses that image for the project's jobs and falls back to
`job_pod.image` only when no pin exists. A resolver failure fails the pod start
rather than silently running a different runtime. Unpin returns the project to
the base image. Pinning does not build, install, or update anything.

The same actions are at `GET/POST/DELETE /projects/{id}/recipe` and the
approved recipe page.

## Forge plan

`recipe.ForgePlan` turns a validated manifest into a Containerfile plan. It
rejects package name/version tokens with whitespace, quotes, or shell
metacharacters before they reach a RUN line, and enforces a non-root final
user. `athanor recipe plan -manifest recipe.yaml` prints it; for a stored
version, use `-id`/`-version` or `GET /recipes/{id}/{version}/plan`. The recipe
page shows the same plan.

`recipe.Forge` is the build orchestration seam: it re-checks the build consent,
renders the plan, and hands it to a `Builder`; only a complete SBOM + digest
result moves the version to `built`. `recipe.PodBuilder` writes the plan into a
private context and passes `BuildSpec{Network:"none"}` to a `PodRunner`; the
runner owns the forge pod, package proxy, SBOM/CVE/signing, and image store.
The production runner is wired only when the operator sets
`ATHANOR_FORGE_IMAGE` to a vetted forge image; the Core starts a package-proxy
socket under `<state>/run/proxy/package.sock` and mounts it into the forge pod.
Without that image, `POST /recipes/{id}/{version}/forge` and
`athanor recipe forge` fail closed.

## Current state

Implemented: the manifest/source/method validators, the deterministic
Containerfile plan, the durable ledger, the API, the CLI, the Recipes UI, and
project pinning into the Job Pod image.

Not yet implemented: proposal generation from a technology need, the isolated
forge build executor, package proxy, SBOM/CVE tooling, signing, and update
detection. Until those land, a proposal is recorded by an operator or an
external forging step and the build result is recorded manually.
