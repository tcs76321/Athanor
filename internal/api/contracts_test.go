package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tcs76321/athanor/internal/contract"
)

type fakeContracts struct {
	c contract.Contract
}

func (f *fakeContracts) Create(_ context.Context, c contract.Contract) (contract.Contract, error) {
	c.ID = "c1"
	c.Hash = "sha256:abc"
	f.c = c
	return c, nil
}
func (f *fakeContracts) Get(_ context.Context, id string) (contract.Contract, error) {
	return f.c, nil
}
func (f *fakeContracts) List(_ context.Context, _ string, _ int) ([]contract.Contract, error) {
	return []contract.Contract{f.c}, nil
}
func (f *fakeContracts) Approve(_ context.Context, _, scope, _ string) (contract.Contract, error) {
	_ = f.c.Approve(scope, "", time.Now().UTC())
	return f.c, nil
}
func (f *fakeContracts) Reject(_ context.Context, _, scope, note string) (contract.Contract, error) {
	_ = f.c.Reject(scope, note, time.Now().UTC())
	return f.c, nil
}
func (f *fakeContracts) Events(_ context.Context, _ string) ([]contract.Event, error) {
	return []contract.Event{{ContractID: "c1", Event: "created"}}, nil
}

func contractFixture() contract.Contract {
	return contract.Contract{
		Goal: "Build a small cited RSS brief",
		Workspace: contract.Workspace{
			Mode: contract.ModeNew, Path: "/tmp/topic-radar",
			Language: "python", TestCommand: "pytest -q",
		},
		Deliverables: []contract.Deliverable{{Path: "src/", Kind: "code"}},
		Network:      contract.Network{Hosts: []contract.Host{{Host: "hnrss.org", Methods: []string{"GET"}}}},
		Commands:     []contract.Command{{Argv: []string{"pytest", "-q"}}},
		Acceptance:   []string{"pytest exits 0"},
	}
}

func TestContractRoutes(t *testing.T) {
	fake := &fakeContracts{}
	a := &API{contracts: fake}
	mux := http.NewServeMux()
	a.Register(mux)

	body, _ := json.Marshal(contractFixture())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/contracts", strings.NewReader(string(body))))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "c1") {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/contracts", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "contracts") {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/contracts/c1/approve",
		strings.NewReader(`{"scope":"plan","note":"ok"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/contracts/c1", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pending") {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "events") {
		t.Fatalf("get body = %s, want embedded events", rec.Body.String())
	}

	// The events are part of GET /contracts/{id}; the old alias route is gone.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/contracts/c1/events", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("events alias status = %d, want 404", rec.Code)
	}
}

func TestContractCreateRejectsUnknownJSONFields(t *testing.T) {
	a := &API{contracts: &fakeContracts{}}
	mux := http.NewServeMux()
	a.Register(mux)

	body := `{"goal":"test","packages":[]}`
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/contracts", strings.NewReader(body)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "packages") {
		t.Fatalf("error body = %s, want it to name the unknown packages field", rec.Body.String())
	}
}
