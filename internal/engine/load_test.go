package engine

import (
	"context"
	"encoding/json"
	"os"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/tcs76321/athanor/internal/config"
	"github.com/tcs76321/athanor/internal/job"
)

// TestConcurrencyLoad is the deterministic evidence run for the capacity
// model (ADR-0144): N jobs are enqueued at once against a fixed 4-slot cap,
// driven by the fake Ollama, and measured from the durable job timestamps.
//
// It asserts invariants (every job terminal, exactly one terminal event per
// job, observed overlap never above the cap) and reports queue/job latency.
// Absolute timings are logged, not asserted: CI hardware varies. Run it with
// ATHANOR_RUN_LOADTEST=1 (make test-load).
func TestConcurrencyLoad(t *testing.T) {
	if os.Getenv("ATHANOR_RUN_LOADTEST") == "" {
		t.Skip("set ATHANOR_RUN_LOADTEST=1 (make test-load) to run the concurrency load")
	}
	const slots = 4
	const jobs = 12
	e := newEnvWithCfg(t, func(c *config.Config) {
		c.Execution.DivergenceCandidates = 1
	})
	e.eng.cap = fixedCap{n: slots}

	ids := make([]string, 0, jobs)
	for i := 0; i < jobs; i++ {
		ids = append(ids, e.submit(t))
	}

	var mu sync.Mutex
	seen := map[string]bool{}
	done := make(chan struct{})
	remaining := jobs
	e.eng.SetOnJobTerminal(func(ctx context.Context, id string, state job.State) {
		if !state.Terminal() {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if seen[id] {
			return
		}
		seen[id] = true
		remaining--
		if remaining == 0 {
			close(done)
		}
	})

	start := time.Now()
	for _, id := range ids {
		e.eng.Enqueue(id)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Minute):
		t.Fatalf("load run did not finish: %d/%d jobs terminal", jobs-remaining, jobs)
	}
	elapsed := time.Since(start)

	for _, id := range ids {
		j, err := e.jobs.Get(context.Background(), id)
		if err != nil {
			t.Fatalf("loading %s: %v", id, err)
		}
		if !j.State.Terminal() {
			t.Fatalf("job %s is %s after the run", id, j.State)
		}
	}

	// Exactly one terminal event per job.
	rows, err := e.db.DB().Query(`
		SELECT job_id, data_json FROM events
		 WHERE category = 'jobs' AND job_id <> ''`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	terminalEvents := map[string]int{}
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			t.Fatal(err)
		}
		var d struct {
			Event string `json:"event"`
			To    string `json:"to"`
		}
		if json.Unmarshal([]byte(raw), &d) != nil {
			continue
		}
		if d.Event == "transition" {
			switch d.To {
			case "completed", "failed", "cancelled":
				terminalEvents[id]++
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if terminalEvents[id] != 1 {
			t.Errorf("job %s has %d terminal events, want 1", id, terminalEvents[id])
		}
	}

	// Observed overlap, from durable timestamps, must never exceed the cap.
	intervals, queue, run := loadTimings(t, e, ids)
	if peak := peakOverlap(intervals); peak > slots {
		t.Errorf("observed overlap %d exceeded the %d-slot cap", peak, slots)
	}
	t.Logf("load: jobs=%d slots=%d wall=%s queue p50/p95=%s/%s run p50/p95=%s/%s peak=%d",
		jobs, slots, elapsed.Round(time.Millisecond),
		percentile(queue, 50).Round(time.Millisecond), percentile(queue, 95).Round(time.Millisecond),
		percentile(run, 50).Round(time.Millisecond), percentile(run, 95).Round(time.Millisecond),
		peakOverlap(intervals))
}

type interval struct {
	start, end time.Time
}

// loadTimings reads enqueue→start and start→finish per job.
func loadTimings(t *testing.T, e *testEnv, ids []string) ([]interval, []time.Duration, []time.Duration) {
	t.Helper()
	var intervals []interval
	var queue, run []time.Duration
	for _, id := range ids {
		var created, started, finished string
		if err := e.db.DB().QueryRow(
			`SELECT created_at, COALESCE(started_at,''), COALESCE(finished_at,'')
			   FROM jobs WHERE id = ?`, id).Scan(&created, &started, &finished); err != nil {
			t.Fatalf("timing %s: %v", id, err)
		}
		c := parseTS(t, created)
		s := parseTS(t, started)
		f := parseTS(t, finished)
		if !s.IsZero() {
			queue = append(queue, s.Sub(c))
		}
		if !s.IsZero() && !f.IsZero() {
			run = append(run, f.Sub(s))
			intervals = append(intervals, interval{start: s, end: f})
		}
	}
	return intervals, queue, run
}

func parseTS(t *testing.T, raw string) time.Time {
	t.Helper()
	if raw == "" {
		return time.Time{}
	}
	ts, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t.Fatalf("parsing timestamp %q: %v", raw, err)
	}
	return ts
}

func percentile(d []time.Duration, p int) time.Duration {
	if len(d) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), d...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	idx := (p * (len(sorted) - 1)) / 100
	return sorted[idx]
}

func peakOverlap(in []interval) int {
	type point struct {
		at    time.Time
		delta int
	}
	points := make([]point, 0, len(in)*2)
	for _, v := range in {
		points = append(points, point{at: v.start, delta: 1}, point{at: v.end, delta: -1})
	}
	sort.Slice(points, func(i, j int) bool {
		if points[i].at.Equal(points[j].at) {
			return points[i].delta < points[j].delta
		}
		return points[i].at.Before(points[j].at)
	})
	cur, peak := 0, 0
	for _, p := range points {
		cur += p.delta
		if cur > peak {
			peak = cur
		}
	}
	return peak
}
