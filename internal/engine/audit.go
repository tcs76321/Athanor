package engine

import (
	"context"
	"log/slog"
	"time"

	"github.com/tcs76321/athanor/internal/store"
)

// audit appends an engine event to the append-only log under the `jobs`
// category (§28.1).
func (e *Engine) audit(ctx context.Context, jobID string, data map[string]any) {
	e.auditCat(ctx, jobID, "jobs", data)
}

// auditCat appends an engine event under an explicit §28.1 category.
// The category-aware variant exists for M5-T4's `inference` rows
// (context calculations, KV-cache pressure — §28.1) and is the seam
// future non-`jobs` engine events use; the plain audit above keeps
// every pre-M5-T4 call site unchanged.
func (e *Engine) auditCat(ctx context.Context, jobID, category string, data map[string]any) {
	// known-issues L26: nil-safe like the other seams. A mis-wired Engine
	// drops the audit row rather than panicking; audit is best-effort.
	if e.db == nil {
		return
	}
	// A phase deadline cancels ctx while the phase is unwinding; an audit row
	// written during that unwind is still important (it explains why the
	// phase failed). Detach cancellation but keep the context values, and
	// bound the write so a stuck DB cannot hold the job goroutine.
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := e.db.AppendEvent(actx, store.Event{Category: category, JobID: jobID, Data: data}); err != nil {
		slog.Error("engine: appending event", "job", jobID, "category", category, "err", err)
	}
}
