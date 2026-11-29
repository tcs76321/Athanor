# ADR 0160 — Shared pod egress proxy

**Status:** accepted · **Date:** 2026-11-28 · **Refs:** ADR-0017 (gateway),
ADR-0139 (two-level network policy), ADR-0158 (browser), ADR-0159 (forge)

## Context

The Browser Pod and the forge pod both need outbound HTTP, but neither may have
direct internet access. The Core already owns the only policy-enforcing client
(`internal/gateway`). Duplicating that logic in each runner would create two
weaker allowlists.

## Decision

1. **One forward proxy, owned by the gateway package.** `gateway.Proxy`
   handles absolute-form HTTP requests and `CONNECT` tunnels. It evaluates the
   same `Policy` and `Resolver` as `Client.Fetch`: allowlist, deny list,
   private-IP guard, and audit.
2. **Connections are pinned.** The proxy dials only the resolved IPs the
   policy returned; it never re-resolves the host on the dial path.
3. **HTTPS is a tunnel, not a MITM.** `CONNECT` is allowed only to an
   allowlisted host; the proxy does not terminate TLS or inspect the stream.
   The caller's TLS session stays end-to-end. Extracted page text is scanned
   by the browser runner before it reaches a prompt.
4. **The proxy is reachable only over a caller-owned listener.** The intended
   wiring is a per-session Unix socket with restrictive permissions, mounted
   into the isolated pod. The pod keeps `--network=none`; its only path is the
   socket.
5. **Every decision is audited** as a `network` event: allowed, denied,
   connect, error, host, URL, and bytes. A nil event logger is valid for tests.
6. **The proxy is not a cache and not a general open proxy.** No TLS
   interception, no authentication injection, no request rewriting beyond
   hop-by-hop header removal.

## Consequences

- Browser and forge runners have one shared, testable egress contract.
- The policy can no longer diverge between the static fetcher and the pods.
- The proxy adds a listener to the trusted Core; the Unix-socket permission
  boundary and the per-session lifetime are part of the runner wiring, not
  this package.
- A caller that needs many large package downloads must set a deliberate
  `MaxBytes`; the default is 64 MiB per response.
