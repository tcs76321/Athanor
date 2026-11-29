# Web access

Athanor treats the web as a **capability ladder**, not a browser product.

| Rung | Capability | Default | Approval |
|---|---|---|---|
| Static | Gateway HTTP + Reader Mode | on | domain allowlist |
| Search | configured engine / SearXNG | when configured | engine host allowlisted |
| JS-rendered | isolated Chromium extracts the DOM | off | project grant |
| Bounded interaction | click/type/scroll/wait, no arbitrary JS | off | HITL per session |
| Assisted auth | user-supervised login | deferred | HITL |

## Static

`internal/gateway` is the only outbound HTTP path. It enforces the allowlist,
deny list, DNS-rebinding guard, per-host rate limit, header sanitization,
response cap, and audit. Reader Mode extracts readable markdown and scans it
for prompt injection. Chat `/fetch` and research tasks use this path.

## JS-rendered

`internal/browser` defines the minimal session contract:

- `navigate`, `wait`, `click`, `type`, `scroll`, `screenshot` only.
- HTTPS host allowlist with label-boundary matching.
- 10 actions, 2 MiB markdown, 4 MiB screenshot, 120 seconds by default.
- The session always closes, including after a failed action.
- No `eval`, upload, download, DevTools, extensions, credentials, or
  persistence.

The production `Runner` will exec a fixed driver inside a `--network=none`
Browser Pod. The only egress is a Unix-socket proxy to the gateway; Chromium
cannot reach Ollama, the Podman socket, the host filesystem, or the open
internet directly. A nil Runner fails closed. The proxy itself now exists
(`gateway.Proxy`, ADR-0160): absolute-form HTTP plus `CONNECT`, same policy and
pinned IPs, no MITM, no cache, audited. The Core starts it on a private Unix
socket under `<state>/run/proxy/network.sock`; set
`ATHANOR_BROWSER_IMAGE` to configure the Browser Pod runner. Chat `/browse <url>` uses the runner when `ATHANOR_BROWSER_IMAGE` is set. The
pod and driver image are not shipped yet; the package currently proves the
policy, allowlist, bounds, and cleanup behavior with a fake runner.

## Now

Chat `/fetch` is static. JS-rendered extraction and bounded interaction are
the next browser implementation step. Authenticated flows are deferred; open
the page in your own browser.
