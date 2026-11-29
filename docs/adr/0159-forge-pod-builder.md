# ADR 0159 — Forge pod builder seam, network-none by default

**Status:** accepted · **Date:** 2026-11-28 · **Refs:** ADR-0157 (recipe
contract and ledger); `internal/recipe` (`PodBuilder`, `BuildSpec`)

## Context

`recipe.Forge` already orchestrates a build-approved recipe: it validates the
build consent, renders the plan, and records a complete SBOM + digest. What is
missing is the actual isolated builder. A shortcut that runs `podman build` on
the host with host networking would bypass the gateway, the package policy, and
the containment posture that make recipes trustworthy. The builder therefore
needs an explicit contract before any execution code is written.

## Decision

1. **The builder receives a private context.** `PodBuilder` writes the
   generated Containerfile into a fresh 0700 directory under a work root,
   passes that directory to a `PodRunner`, and removes it when the build
   returns.
2. **The default network mode is `none`.** `BuildSpec.Network` is set to
   `"none"`. A runner that needs packages must expose a local package proxy on
   a socket/mount and keep the pod network off; it may not switch the build to
   host networking.
3. **The output image repository comes from the manifest.** The plan's
   `Manifest.Image` is the tag repository; the runner returns the resulting
   `sha256:` digest and SBOM. The builder refuses an incomplete result.
4. **The runner owns the hard parts.** The production Runner is responsible
   for the forge pod, package proxy, SBOM, CVE scan, signature, and image
   store. Those are not implemented here; a nil Runner fails closed and the
   forge route answers 503.
5. **The builder is not a general command surface.** It takes a `Plan`, not a
   user Containerfile or a shell string. The package tokens are already
   validated by `ForgePlan`; the builder only materializes that plan.

## Consequences

- The orchestration and its failure modes are testable without Podman.
- No production build can run until the runner and package proxy exist; that
  is intentional.
- The package proxy and runner are the next major security design, not a
  wiring detail.
- A future runner can be tested against the same `BuildSpec` contract without
  changing the recipe ledger.
