#!/bin/sh
# F5: per-package statement-coverage floor for the security-critical packages.
#
# `make cover` reports a whole-tree number, which a well-covered package can
# mask a regression in a weakly-covered one behind. This gate pins a
# conservative floor (a few points under the measured baseline) on the
# packages where a silent hole matters most, so a regression fails CI rather
# than hiding in an aggregate.
#
# Usage: `make cover-check` (or `sh scripts/cover-check.sh`) from the repo
# root. Bump a floor deliberately when coverage improves; lowering one is a
# decision that should be explained in the commit.
#
# `internal/gate` is intentionally absent: it is test-only (its "code" is the
# executable gates themselves), so `go test -cover` reports no statements.

set -eu

CGO_ENABLED=1
export CGO_ENABLED
GO_TAGS="-tags sqlite_fts5"

# "<module-relative package>:<floor percent>" pairs.
# Floors sit a few points below the measured baseline (2026-10-24) and are
# raised deliberately when coverage improves; lowering one belongs in the
# commit message. The engine/store/config/MCE/scheduler/API/UI packages were
# added in M9-H1 because their rows were previously unfloored.
#
# internal/engine/phases and internal/engine/contextasm are intentionally
# absent: their orchestration is exercised by the engine integration suite, so
# the package-local number (only same-package tests) understates the real
# coverage. Their pure helpers have focused package tests.
#
# 2026-11-22: intake/planning/readmodel were added after the engine and UI
# read-model refactors stabilized their interfaces (ADR-0145). Baselines at
# measurement: intake 57.3, planning 53.2, readmodel 74.6, ui 70.2, assist 82.5.
FLOORS="
internal/airlock/paths:60
internal/airlock/ingress:60
internal/airlock/egress:45
internal/airlock/scanner:75
internal/gateway:80
internal/toolenvelope:90
internal/internalapi:65
internal/internalapi/runner:55
internal/jobpod:80
internal/mce/division:78
internal/engine:70
internal/engine/acceptance:75
internal/engine/jobstate:70
internal/engine/repair:90
internal/store:75
internal/config:75
internal/mce:75
internal/scheduler:70
internal/api:60
internal/ui:67
internal/project:55
internal/evaluation:55
internal/composition:65
internal/assist:79
internal/operator:80
internal/onboard:80
internal/finetune:65
internal/intake:54
internal/planning:50
internal/readmodel:71
"

status=0
for entry in $FLOORS; do
	pkg=${entry%:*}
	floor=${entry#*:}
	out=$(go test $GO_TAGS -cover "./$pkg/" 2>&1 || true)
	pct=$(printf '%s\n' "$out" | sed -n 's/.*coverage: \([0-9.]*\)% of statements.*/\1/p' | tail -1)
	if [ -z "$pct" ]; then
		printf 'FAIL %s: no coverage reported\n' "$pkg"
		printf '%s\n' "$out" | tail -5
		status=1
		continue
	fi
	if awk -v p="$pct" -v f="$floor" 'BEGIN { exit !(p + 0 >= f + 0) }'; then
		printf 'ok   %s: %s%% (floor %s%%)\n' "$pkg" "$pct" "$floor"
	else
		printf 'FAIL %s: %s%% < floor %s%%\n' "$pkg" "$pct" "$floor"
		status=1
	fi
done

exit $status
