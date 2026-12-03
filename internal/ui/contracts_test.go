package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tcs76321/athanor/internal/contract"
)

type fakeContracts struct {
	c       contract.Contract
	approve string
	reject  string
}

func (f *fakeContracts) List(_ context.Context, _ string, _ int) ([]contract.Contract, error) {
	return []contract.Contract{f.c}, nil
}
func (f *fakeContracts) LatestForProject(_ context.Context, _ string) (contract.Contract, error) {
	return f.c, nil
}
func (f *fakeContracts) Get(_ context.Context, _ string) (contract.Contract, error) {
	return f.c, nil
}
func (f *fakeContracts) Approve(_ context.Context, _, scope, _ string) (contract.Contract, error) {
	f.approve = scope
	_ = f.c.Approve(scope, "", time.Now())
	return f.c, nil
}
func (f *fakeContracts) Reject(_ context.Context, _, scope, note string) (contract.Contract, error) {
	f.reject = scope
	_ = f.c.Reject(scope, note, time.Now())
	return f.c, nil
}
func (f *fakeContracts) Events(_ context.Context, _ string) ([]contract.Event, error) {
	return []contract.Event{{ContractID: "c1", Event: "created"}}, nil
}

func contractPageFixture(t *testing.T) (*UI, *fakeContracts) {
	t.Helper()
	c := contract.Contract{
		ID: "c1", Goal: "Build Topic Radar",
		Workspace: contract.Workspace{
			Mode: contract.ModeNew, Path: "/tmp/topic-radar",
			Language: "python", TestCommand: "pytest -q",
		},
		Deliverables: []contract.Deliverable{{Path: "src/", Kind: "code"}},
		Network:      contract.Network{Hosts: []contract.Host{{Host: "hnrss.org", Methods: []string{"GET"}}}},
		Commands:     []contract.Command{{Argv: []string{"pytest", "-q"}}},
		Acceptance:   []string{"pytest exits 0"},
	}
	c.Hash = "sha256:test"
	fake := &fakeContracts{c: c}
	u := New(Deps{Contracts: fake})
	return u, fake
}

func TestContractPagesRenderAndApprove(t *testing.T) {
	u, fake := contractPageFixture(t)
	mux := http.NewServeMux()
	u.Register(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ui/contracts", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Build Topic Radar") {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ui/contracts/c1", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "plan") {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}

	form := url.Values{"scope": {"plan"}, "action": {"approve"}, "note": {"ok"}}
	req := httptest.NewRequest(http.MethodPost, "/ui/contracts/c1/decision", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body.String())
	}
	if fake.approve != "plan" {
		t.Fatalf("approved = %q", fake.approve)
	}
}
