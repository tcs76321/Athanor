# ADR 0157 — Capability recipes and the three-key gate

**Status:** accepted · **Date:** 2026-11-28 · **Refs:** ADR-0079 (no plugin
runtime), ADR-0156 (engine-routed chat); `internal/recipe`

## Context

Athanor's base pod is Python plus the basics. Every other technology — .NET for
a Godot game, Node for a web project, a data stack, a media toolchain — must be
addable without turning Athanor into a plugin platform. The operator should not
have to edit a Dockerfile or trust a third-party "Godot plugin"; Athanor should
be able to propose a new pod recipe, show the evidence, and let the user decide.

Three trust problems meet here:

1. **Supply chain.** A recipe runs install code and becomes an execution
   environment. An unpinned base, a `curl | sh` line, or an unofficial mirror
   defeats the container boundary before the first job.
2. **Model overreach.** A local model can summarize documentation and notice
   risks, but it cannot be the authority that approves code execution.
3. **Consent drift.** A one-time install approval is not an update approval.
   Capabilities must be re-consented when they change.

## Decision

1. **A recipe is a standard OCI image plus a typed manifest.** It carries no
   Athanor code and cannot grant tools, network, credentials, or a plugin API.
   The manifest names the base digest, official sources with hashes/signatures,
   a closed install method, pinned packages, commands, checks, resources, and
   capabilities.

2. **The install method set is closed.** `apt`, `dnf`, `apk`, `pip`, `npm`,
   `nuget`, `cargo`, and `tarball`. There is no `script` method, so `curl | sh`
   cannot be expressed. A tarball must carry a `sha256:` digest. Brew is a
   macOS host installer and is not a pod method.

3. **The source policy is an official allowlist.** The default names vendor
   sites and package registries; the match is on a label boundary, so
   `evilpython.org` does not match `python.org`. A test-only `AllowAnyHTTPS`
   escape hatch is explicit and must never be the production default.

4. **The three-key gate.** A recipe becomes usable only when:
   - the **engine** validates the manifest, source policy, pins, digest,
     signature, SBOM, CVE/license results, and forge tests;
   - the **model** provides a cited, structured review (`recommend`,
     `caution`, `reject`) that binds to the evidence hash; it is advisory and
     can never approve;
   - the **user** records a consent for the build and a separate consent for
     use, each bound to the evidence and review hashes.
   A deterministic engine failure cannot be overridden; a model "reject" can be
   overridden only with a recorded reason.

5. **Build and use are separate consents.** Building runs install code in the
   forge, so it is approved first. Use makes the built image available to
   projects and requires an approved manifest (`ValidateApproved`: SBOM +
   image digest) and the build consent. Updates repeat both gates; there is no
   auto-update.

6. **The manifest and consent types are pure.** The types and validators have
   no model or filesystem dependency. The forge, evidence fetcher, and UI are
   later wiring over them. This keeps the trust rules testable without a
   container.

7. **The consent ledger is durable.** Migration 0063 adds
   `recipe_versions` (status, manifest/evidence/review hashes, SBOM, image
   digest), `recipe_consents` (build/use stage, decision, scope, evidence and
   review hashes), and append-only `recipe_events`. The store enforces the
   ordering: build consent → build result → use consent, and a consent whose
   hashes do not match the stored evidence is rejected. There is no update
   path that skips a gate.

8. **The base pod remains pre-approved.** Python plus the basics is the
   installed default. Every additional technology is a recipe and a consent,
   including "just add C#."

9. **A project pin is the only execution bridge.** Migration 0064 adds
   `project_recipes` (one row per project, FK to the approved recipe version).
   `Store.Pin` requires an approved version, a valid SBOM, a digest, and an
   image repository; the pin stores `Image@Digest`. The Job Pod lifecycle
   reads the pin and uses that image for the project; no pin keeps
   `job_pod.image`. Unpinning returns the project to the base image. Pinning
   does not build, install, or update anything.

10. **The forge plan is deterministic and pre-execution.** `ForgePlan` renders
    the Containerfile for apt/dnf/apk/pip/npm/cargo/nuget, rejects package
    tokens outside a shell-safe alphabet before they reach a RUN line, enforces
    a non-root final user, and refuses tarball plans until download/verify is
    implemented. The plan is not a build; the forge executor remains a separate
    gated step.

11. **The forge is an explicit, fail-closed seam.** `Forge.Build` requires a
    build-approved record and its recorded build consent, renders the plan, and
    hands it to a `Builder`; only a complete SBOM + digest result is recorded.
    A nil builder fails closed and the forge route answers 503. The production
    builder (isolated package proxy, SBOM/CVE/signing) is not wired yet.

12. **The surface is the governed transition set.** `GET/POST /recipes`,
   `GET /recipes/{id}/{version}`, and the decision/build/revoke routes expose
   proposal, consent, build result, rejection, and revocation only. There is
   deliberately no route that installs a recipe, edits a toolchain, or starts
   a build; the forge is a later, separately gated executor. `athanor recipes`
   and `athanor recipe …` are the headless equivalent, and a decision reads the
   stored evidence/review hashes rather than accepting them from the caller.
   The `/ui/recipes` pages show the manifest, cited review, hashes, consent
   history, and audit trail; their forms record build/use approval, rejection,
   and revocation only. There is no install control.

## Consequences

- Adding a technology is a governed event, not a config edit or a plugin
  install.
- The model can help find the official install method and flag risks, but a
  hallucinated source fails the evidence fetch and a model verdict never
  unlocks a recipe.
- Recipes are versioned and revocable; a project pins a version and an update
  is a new consent.
- The consent ledger is implemented (migration 0063). The forge, package
  proxy, and SBOM/CVE tooling are the next implementation steps; this ADR
  fixes their contract.
- The closed method set means a technology with no official package and no
  signed tarball cannot be added until the operator chooses a vetted path. That
  is the intended trade.
