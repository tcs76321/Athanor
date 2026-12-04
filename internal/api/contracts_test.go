package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tcs76321/athanor/internal/contract"
)

type fakeContracts struct {
	c           contract.Contract
	getErr      error
	listErr     error
	createErr   error
	decisionErr error
}

func (f *fakeContracts) Create(_ context.Context, c contract.Contract) (contract.Contract, error) {
	if f.createErr != nil {
		return contract.Contract{}, f.createErr
	}
	c.ID = "c1"
	c.Hash = "sha256:abc"
	f.c = c
	return c, nil
}
func (f *fakeContracts) Get(_ context.Context, id string) (contract.Contract, error) {
	if f.getErr != nil {
		return contract.Contract{}, f.getErr
	}
	return f.c, nil
}
func (f *fakeContracts) List(_ context.Context, _ string, _ int) ([]contract.Contract, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return []contract.Contract{f.c}, nil
}
func (f *fakeContracts) Approve(_ context.Context, _, scope, _ string) (contract.Contract, error) {
	if f.decisionErr != nil {
		return contract.Contract{}, f.decisionErr
	}
	_ = f.c.Approve(scope, "", time.Now().UTC())
	return f.c, nil
}
func (f *fakeContracts) Reject(_ context.Context, _, scope, note string) (contract.Contract, error) {
	if f.decisionErr != nil {
		return contract.Contract{}, f.decisionErr
	}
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
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/contracts/c1/reject",
		strings.NewReader(`{"scope":"plan","note":"no"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("reject: %d %s", rec.Code, rec.Body.String())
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

func TestWriteContractError(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		want     int
		contains string
		excludes string
	}{
		{
			name:     "not found",
			err:      fmt.Errorf("load: %w", contract.ErrNotFound),
			want:     http.StatusNotFound,
			contains: "contract not found",
		},
		{
			name:     "validation",
			err:      &contract.ValidationError{Problems: []string{"goal is required"}},
			want:     http.StatusBadRequest,
			contains: "goal is required",
		},
		{
			name:     "unknown scope",
			err:      fmt.Errorf("approve: %w", contract.ErrScopeNotPartOfContract),
			want:     http.StatusBadRequest,
			contains: "scope",
		},
		{
			name:     "internal",
			err:      errors.New("sql: database is locked"),
			want:     http.StatusInternalServerError,
			contains: "could not complete",
			excludes: "sql",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeContractError(rec, tc.err)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
			body := rec.Body.String()
			if tc.contains != "" && !strings.Contains(body, tc.contains) {
				t.Fatalf("body = %s, want %q", body, tc.contains)
			}
			if tc.excludes != "" && strings.Contains(body, tc.excludes) {
				t.Fatalf("body = %s, must not contain %q", body, tc.excludes)
			}
		})
	}
}

func TestContractGetNotFound(t *testing.T) {
	a := &API{contracts: &fakeContracts{getErr: fmt.Errorf("%w: c1", contract.ErrNotFound)}}
	mux := http.NewServeMux()
	a.Register(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/contracts/c1", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", rec.Code, rec.Body.String())
	}
}

func TestWriteInternalErrorDoesNotLeak(t *testing.T) {
	rec := httptest.NewRecorder()
	writeInternalError(rec, errors.New("sql: no such table: secrets"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if body := rec.Body.String(); strings.Contains(body, "sql") {
		t.Fatalf("body = %s, must not leak driver detail", body)
	}
}

func TestContractHandlerErrors(t *testing.T) {
	t.Run("create validation", func(t *testing.T) {
		a := &API{contracts: &fakeContracts{createErr: &contract.ValidationError{Problems: []string{"goal is required"}}}}
		mux := http.NewServeMux()
		a.Register(mux)
		body, _ := json.Marshal(contractFixture())
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/contracts", strings.NewReader(string(body))))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "goal is required") {
			t.Fatalf("create validation: %d %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("list internal", func(t *testing.T) {
		a := &API{contracts: &fakeContracts{listErr: errors.New("sql: database is locked")}}
		mux := http.NewServeMux()
		a.Register(mux)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/contracts", nil))
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("list internal status = %d, want 500", rec.Code)
		}
		if strings.Contains(rec.Body.String(), "sql") {
			t.Fatalf("list body = %s, must not leak driver detail", rec.Body.String())
		}
	})

	t.Run("decision unknown scope", func(t *testing.T) {
		a := &API{contracts: &fakeContracts{decisionErr: fmt.Errorf("%w: nope", contract.ErrScopeNotPartOfContract)}}
		mux := http.NewServeMux()
		a.Register(mux)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/contracts/c1/approve",
			strings.NewReader(`{"scope":"plan","note":"ok"}`)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("decision status = %d, want 400: %s", rec.Code, rec.Body.String())
		}
	})
}
