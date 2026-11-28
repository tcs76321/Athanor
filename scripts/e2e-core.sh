#!/usr/bin/env sh
# CI-only Playwright smoke against the supported Core Pod (ADR-0149's runtime
# posture; P0-T7). This is not a product dependency: Node and Playwright exist
# only in CI and on a developer machine.
#
# Usage:
#   make build jobpod-image core-image
#   (cd e2e && npm install && npx playwright install --with-deps chromium)
#   sh scripts/e2e-core.sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
BIN="${BIN:-$ROOT/bin/athanor}"
CORE_IMAGE="${CORE_IMAGE:-athanor-core:latest}"
JOBPOD_IMAGE="${JOBPOD_IMAGE:-athanor-jobpod:latest}"
NAME="athanor-e2e-$$"
STATE_VOL="athanor-e2e-state-$$"
WORK_VOL="athanor-e2e-work-$$"
ADDR="${ATHANOR_E2E_ADDR:-127.0.0.1:7420}"
TMP=$(mktemp -d "${TMPDIR:-/tmp}/athanor-e2e.XXXXXX")

cleanup() {
    podman stop --time 10 "$NAME" >/dev/null 2>&1 || true
    podman rm -f "$NAME" >/dev/null 2>&1 || true
    podman volume rm -f "$STATE_VOL" "$WORK_VOL" >/dev/null 2>&1 || true
    rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

if [ ! -x "$BIN" ]; then
    echo "e2e-core: missing $BIN (run make build)" >&2
    exit 1
fi
if ! podman image exists "$CORE_IMAGE" || ! podman image exists "$JOBPOD_IMAGE"; then
    echo "e2e-core: missing images (run make core-image jobpod-image)" >&2
    exit 1
fi
if [ ! -d "$ROOT/e2e/node_modules/@playwright/test" ]; then
    echo "e2e-core: Playwright is not installed; run (cd e2e && npm install && npx playwright install chromium)" >&2
    exit 1
fi

mkdir -p "$TMP/tokens" "$TMP/scratch"
"$BIN" init -core -out "$TMP/config.yaml" \
    -token-host-dir "$TMP/tokens" -scratch-host-dir "$TMP/scratch" \
    -jobpod-image "$JOBPOD_IMAGE" >/dev/null

"$BIN" start -skip-doctor -config "$TMP/config.yaml" \
    -core-image "$CORE_IMAGE" -container-name "$NAME" \
    -state-volume "$STATE_VOL" -workspace-volume "$WORK_VOL" \
    -addr "$ADDR"

# Wait for the first-use page, not just /healthz: the UI is the subject.
i=0
while [ "$i" -lt 30 ]; do
    if curl -fsS --max-time 3 "http://$ADDR/ui/welcome" >/dev/null 2>&1; then
        break
    fi
    i=$((i + 1))
    sleep 1
done
if ! curl -fsS --max-time 3 "http://$ADDR/ui/welcome" >/dev/null 2>&1; then
    echo "e2e-core: /ui/welcome did not become reachable" >&2
    podman logs --tail 80 "$NAME" >&2 2>&1 || true
    exit 1
fi

cd "$ROOT/e2e"
ATHANOR_E2E_BASE_URL="http://$ADDR" npx playwright test
