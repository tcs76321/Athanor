# ADR 0158 — Minimal browser extraction, not a browser product

**Status:** accepted · **Date:** 2026-11-28 · **Refs:** ADR-0137 (untrusted
content), ADR-0139 (two-level network policy), ADR-0156 (chat); `internal/browser`

## Context

Some sources require JavaScript. The existing gateway is a static HTTP client
plus Reader Mode; it deliberately does not run JavaScript. Adding a full browser
would create a large, stateful, credentialed attack surface. What Athanor needs
is narrower: open one page, wait for it to settle, optionally perform a small
set of interactions, and return extracted text.

## Decision

1. **A browser session is a closed protocol.** `internal/browser` exposes
   `navigate`, `wait`, `click`, `type`, `scroll`, and `screenshot`. There is no
   `eval`, upload, download, DevTools, extension, or arbitrary JavaScript op.
2. **The URL and host are checked before opening.** HTTPS only; host suffix
   matching is label-bound, so `evil.example.org` does not match `example.org`.
3. **Every session is bounded.** A default of 10 actions, 2 MiB extracted
   markdown, 4 MiB screenshot, and 120 seconds. A larger page is marked
   truncated, never silently presented as complete.
4. **The session always closes.** A failed action or extraction still closes
   the runner session with a detached bounded context.
5. **The Runner is a pod adapter, not the Core.** The production Runner will
   exec a fixed driver in a `--network=none` Browser Pod whose only egress is a
   Unix-socket proxy to the gateway. Chromium cannot reach Ollama, the Podman
   socket, the host filesystem, or the open internet directly.
6. **No persistence, credentials, or downloads.** A fresh profile per session,
   no cookies across sessions, no credential injection in v1, and no file
   downloads. Screenshots are untrusted artifacts.
7. **The seam fails closed.** A nil Runner or an unconfigured proxy returns an
   error; the package never opens a socket itself.

## Consequences

- JS-heavy pages can be read without turning Athanor into a browsing product.
- The dangerous surface is confined to the Runner/pod and the proxy; the
  `internal/browser` contract is small and testable.
- The production Browser Pod and proxy are not implemented yet. The package
  currently proves the policy, action allowlist, bounds, and cleanup behavior
  with a fake runner.
- Authenticated flows remain deferred; the user can open the page in their own
  browser.
