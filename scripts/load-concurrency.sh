#!/bin/sh
# Concurrency load diagnostic (ADR-0144).
#
# Starts the host binary against a throwaway state dir, submits N text projects
# (each starts one job), waits for every job to reach a terminal state, and
# reports queue latency (created_at -> started_at), run latency
# (started_at -> finished_at), observed overlap, and SQLite lock errors.
#
# The host binary is a development tool (ADR-0126); this is diagnostic
# evidence, not a headline benchmark. The Core Pod run is the supported shape.
#
# Usage:
#   sh scripts/load-concurrency.sh
#   LOAD_JOBS=8 LOAD_MODEL=granite4.2:3b sh scripts/load-concurrency.sh
#
# Environment:
#   LOAD_JOBS   number of projects/jobs (default 4)
#   LOAD_SLOTS  max_concurrent_jobs (default 4)
#   LOAD_MODEL  generator model (default granite4.2:3b)
#   LOAD_JUDGE_MODEL  cross-family security/judge model (default gemma4:e4b-mlx)
#   LOAD_ADDR   loopback address (default 127.0.0.1:7421)
#   LOAD_KEEP   set to 1 to keep the temp state/config/log
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
BIN=${BIN:-$ROOT/bin/athanor}
JOBS=${LOAD_JOBS:-4}
SLOTS=${LOAD_SLOTS:-4}
MODEL=${LOAD_MODEL:-granite4.2:3b}
JUDGE=${LOAD_JUDGE_MODEL:-gemma4:e4b-mlx}
ADDR=${LOAD_ADDR:-127.0.0.1:7421}
OLLAMA=${OLLAMA_URL:-http://127.0.0.1:11434}
KEEP=${LOAD_KEEP:-0}

if [ ! -x "$BIN" ]; then
	echo "load-concurrency: $BIN is missing; run make build first" >&2
	exit 1
fi

WORK=$(mktemp -d "${TMPDIR:-/tmp}/athanor-load.XXXXXX")
STATE=$WORK/state
CONFIG=$WORK/config.yaml
LOG=$WORK/core.log
PID=

cleanup() {
	if [ -n "$PID" ] && kill -0 "$PID" 2>/dev/null; then
		kill "$PID" 2>/dev/null || true
		wait "$PID" 2>/dev/null || true
	fi
	if [ "$KEEP" = "1" ]; then
		echo "load-concurrency: kept $WORK"
	else
		rm -rf "$WORK"
	fi
}
trap cleanup EXIT INT TERM

mkdir -p "$STATE"
cat >"$CONFIG" <<YAML
version: 2
agent:
  active_hours: "00:00-24:00"
inference:
  default_backend: ollama
  ollama_url: "$OLLAMA"
  cloud_enabled: false
personas:
  wide:
    model: "$MODEL"
    context_target: 32768
    temperature: 0.7
  tall:
    model: "$MODEL"
    context_target: 32768
    temperature: 0.4
  main:
    model: "$MODEL"
    context_target: 32768
    temperature: 0.7
  security:
    model: "$JUDGE"
    context_target: 32768
    temperature: 0.0
  alternative:
    model: "$MODEL"
    context_target: 32768
    temperature: 0.5
limits:
  max_concurrent_jobs: $SLOTS
  max_concurrent_llm_calls: 1
execution:
  divergence_candidates: 1
  phase_wall_time_budgets:
    planning: "300s"
    evaluating: "300s"
    default: "300s"
strategy_analysis:
  enabled: false
network:
  external_api_host_allowlist:
    - "$ADDR"
power:
  require_ac_for_deep_work: false
backup:
  auto: false
YAML

"$BIN" -config "$CONFIG" -state-dir "$STATE" -addr "$ADDR" >"$LOG" 2>&1 &
PID=$!

i=0
while [ "$i" -lt 60 ]; do
	if curl -fsS "http://$ADDR/healthz" >/dev/null 2>&1; then
		break
	fi
	i=$((i + 1))
	sleep 1
done
if ! curl -fsS "http://$ADDR/healthz" >/dev/null 2>&1; then
	echo "load-concurrency: daemon did not become healthy; log follows" >&2
	tail -40 "$LOG" >&2
	exit 1
fi

n=0
while [ "$n" -lt "$JOBS" ]; do
	"$BIN" project create -addr "http://$ADDR" \
		-name "load-$n-$$" -onramp direct \
		-checks '{"min_words": 20, "max_words": 180, "no_placeholders": true}' \
		-goal "Write a short paragraph about why local-first software matters." >/dev/null
	n=$((n + 1))
done

DB=$(find "$STATE" -maxdepth 1 -name '*.db' | head -1)
if [ -z "$DB" ]; then
	echo "load-concurrency: no state database under $STATE" >&2
	exit 1
fi

# Wait for every job to reach a terminal state.
i=0
while [ "$i" -lt 600 ]; do
	pending=$(sqlite3 "$DB" "SELECT COUNT(*) FROM jobs WHERE state NOT IN ('completed','failed','cancelled');")
	if [ "$pending" = "0" ] && [ "$(sqlite3 "$DB" 'SELECT COUNT(*) FROM jobs;')" -ge "$JOBS" ]; then
		break
	fi
	i=$((i + 1))
	sleep 1
done
if [ "$pending" != "0" ]; then
	echo "load-concurrency: $pending jobs did not finish; log follows" >&2
	tail -40 "$LOG" >&2
	exit 1
fi

sqlite3 -separator ' ' "$DB" "
	SELECT (julianday(started_at) - julianday(created_at)) * 86400.0,
	       (julianday(finished_at) - julianday(started_at)) * 86400.0
	  FROM jobs
	 WHERE started_at <> '' AND finished_at <> ''" >"$WORK/timings.txt"

pct() {
	sort -n | awk -v p="$1" '
		{ a[NR] = $1 }
		END {
			if (NR == 0) { print "n/a"; exit }
			idx = int((p / 100) * (NR - 1)) + 1
			printf "%.0f", a[idx] * 1000
		}'
}

queue_p50=$(awk '{print $1}' "$WORK/timings.txt" | pct 50)
queue_p95=$(awk '{print $1}' "$WORK/timings.txt" | pct 95)
run_p50=$(awk '{print $2}' "$WORK/timings.txt" | pct 50)
run_p95=$(awk '{print $2}' "$WORK/timings.txt" | pct 95)
peak=$(sqlite3 "$DB" "
	SELECT MAX(overlap) FROM (
	  SELECT COUNT(*) AS overlap
	    FROM jobs a JOIN jobs b
	      ON a.id <> b.id
	     AND a.started_at < b.finished_at
	     AND b.started_at < a.finished_at
	   GROUP BY a.id
	);")
locked=$(grep -c 'database is locked' "$LOG" 2>/dev/null || true)
completed=$(sqlite3 "$DB" "SELECT COUNT(*) FROM jobs WHERE state = 'completed';")
failed=$(sqlite3 "$DB" "SELECT COUNT(*) FROM jobs WHERE state = 'failed';")
wall=$(sqlite3 "$DB" "SELECT printf('%.1f', (julianday(MAX(finished_at)) - julianday(MIN(created_at))) * 86400.0) FROM jobs;")
if [ "${peak:-0}" -lt 1 ] && [ "$completed" -gt 0 ]; then
	peak=1
fi

printf 'load-concurrency: jobs=%s slots=%s model=%s judge=%s\n' "$JOBS" "$SLOTS" "$MODEL" "$JUDGE"
printf '  completed=%s failed=%s wall_s=%s lock_errors=%s peak_overlap=%s\n' "$completed" "$failed" "$wall" "$locked" "${peak:-0}"
printf '  queue ms p50=%s p95=%s\n' "$queue_p50" "$queue_p95"
printf '  run   ms p50=%s p95=%s\n' "$run_p50" "$run_p95"
if [ "$KEEP" != "1" ]; then
	echo "  (set LOAD_KEEP=1 to keep the state/config/log)"
fi
