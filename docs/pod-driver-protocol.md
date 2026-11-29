# Browser and forge pod driver protocol

The Core starts a Browser Pod or Forge Pod with `--network=none`, mounts the
only approved inputs, and execs one fixed driver. The pod image is responsible
for Chromium/buildah, SBOM/CVE/signing, and the proxy bridge. The Core never
execs a host browser or a host build.

## Common pod contract

| Item | Browser Pod | Forge Pod |
|---|---|---|
| Pod image | `ATHANOR_BROWSER_IMAGE` | `ATHANOR_FORGE_IMAGE` |
| Driver | `/usr/local/bin/browser-driver` | `/usr/local/bin/forge-builder` |
| Proxy socket | `/run/athanor-proxy` (network proxy) | `/run/athanor-proxy` (package proxy) |
| Context | none | `/workspace/repo` (read-only) |
| Network | `none` | `none` |
| User | non-root | non-root after install |
| Lifetime | one session | one build |

The driver receives one JSON object on stdin and prints one JSON object on
stdout. A non-zero exit means the Core reports the driver's stderr and closes
the session.

## `browser-driver`

Inputs:

```json
{"op":"open","url":"https://example.com"}
{"op":"act","action":{"op":"click","selector":"main a"}}
{"op":"extract"}
```

Rules:

- The driver itself must also reject a non-HTTPS or off-allowlist URL; the
  Core's policy is the first gate, not the only one.
- The action set is closed: `navigate`, `wait`, `click`, `type`, `scroll`,
  `screenshot`. Do not implement `eval`, uploads, downloads, DevTools, or
  extensions.
- One fresh profile per pod; no cookies or credentials persist.
- `extract` prints:

```json
{
  "url": "https://example.com/final",
  "title": "Example",
  "markdown": "…",
  "status": 200,
  "truncated": false
}
```

`markdown` is the extracted readable text. `screenshot` is optional base64. The
Core caps markdown at 2 MiB and screenshots at 4 MiB by default.

## `forge-builder`

Inputs:

```json
{
  "containerfile": "/workspace/repo/Containerfile",
  "image": "ghcr.io/athanor/python-base",
  "network": "none"
}
```

Rules:

- Read the generated Containerfile from `/workspace/repo`; do not accept a
  user-supplied Dockerfile.
- Keep the build network off. Fetch packages through the package proxy socket
  (or a local cache mounted into the pod), never via host networking.
- Produce the SBOM and image digest, sign where configured, and store the image
  in the builder's local store/registry.
- Print:

```json
{
  "sbom": "{\"packages\":[]}",
  "digest": "sha256:…",
  "logs": "bounded build log"
}
```

An incomplete result (missing SBOM or digest) is a failed build. The Core
records the result through `recipe.Forge` and leaves the version
`build_approved` on failure.

## Current status

The Core-side adapters, proxy sockets, policy, and JSON parsing are
implemented. The two images and their drivers are not shipped in the repository
yet; without `ATHANOR_BROWSER_IMAGE` or `ATHANOR_FORGE_IMAGE`, `/browse` and
`recipe forge` fail closed.
