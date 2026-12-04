package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/alarms"
)

type fakeAlarms struct {
	list     []alarms.Alarm
	err      error
	resolved string
}

func (f *fakeAlarms) Active(context.Context) ([]alarms.Alarm, error) { return f.list, f.err }

func (f *fakeAlarms) Resolve(_ context.Context, id string) error {
	f.resolved = id
	return f.err
}

func TestAlarmRoutesUnconfigured(t *testing.T) {
	a := &API{}
	mux := http.NewServeMux()
	a.Register(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/alarms", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("list status = %d, want 503", rec.Code)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/alarms/a1/resolve", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("resolve status = %d, want 503", rec.Code)
	}
}

func TestAlarmRoutes(t *testing.T) {
	fake := &fakeAlarms{list: []alarms.Alarm{}}
	a := &API{alarms: fake}
	mux := http.NewServeMux()
	a.Register(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/alarms", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "alarms") {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/alarms/a1/resolve", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("resolve: %d %s", rec.Code, rec.Body.String())
	}
	if fake.resolved != "a1" {
		t.Fatalf("resolved = %q, want a1", fake.resolved)
	}
}

func TestAlarmRouteErrors(t *testing.T) {
	fake := &fakeAlarms{err: errors.New("boom")}
	a := &API{alarms: fake}
	mux := http.NewServeMux()
	a.Register(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/alarms", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("list status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("list body = %s, must not leak the internal error", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/alarms/a1/resolve", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("resolve status = %d, want 404", rec.Code)
	}
}
