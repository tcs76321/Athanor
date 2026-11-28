package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/internal/telemetry"
	"github.com/tcs76321/athanor/migrations"
)

func TestMetricsRoute(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "metrics.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := store.Migrate(st.DB(), migrations.FS, ""); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := st.DB().ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO projects (id, name, goal) VALUES ('p1','proj','build things that last')`)
	exec(`INSERT INTO tasks (id, project_id, title, status) VALUES ('t1','p1','do work','completed')`)
	exec(`INSERT INTO jobs (id, task_id, project_id, state) VALUES ('j1','t1','p1','completed')`)
	if _, err := st.AppendEvent(ctx, store.Event{Category: "jobs", JobID: "j1", ProjectID: "p1",
		Data: map[string]any{"event": "llm_call", "phase": "planning", "model": "m1",
			"prompt_tokens": 100, "completion_tokens": 50}}); err != nil {
		t.Fatal(err)
	}

	a := New(nil, nil, nil, nil, nil, st)
	mux := http.NewServeMux()
	a.Register(mux)
	req := httptest.NewRequest(http.MethodGet, "/metrics?hours=24", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var report telemetry.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if report.Jobs != 1 || report.Tokens != 150 {
		t.Fatalf("report = %+v", report)
	}
	if !report.Since.Before(time.Now()) || !report.Until.After(report.Since) {
		t.Fatalf("window = %s..%s", report.Since, report.Until)
	}

	a.SetTelemetryEnabled(false)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("disabled status = %d, want 404", rec.Code)
	}
}
