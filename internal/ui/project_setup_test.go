package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tcs76321/athanor/internal/environment"
)

type fakeEnvironment struct{ projectID string }

func (f *fakeEnvironment) Setup(_ context.Context, projectID string) (environment.Spec, error) {
	f.projectID = projectID
	return environment.Spec{Language: "python", TestCommand: "pytest -q"}, nil
}

func TestProjectSetupAction(t *testing.T) {
	fake := &fakeEnvironment{}
	u := New(Deps{Setup: fake})
	mux := http.NewServeMux()
	u.Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/ui/projects/p1/setup", nil))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if fake.projectID != "p1" {
		t.Fatalf("setup project = %q", fake.projectID)
	}
}
