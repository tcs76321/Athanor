package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/tcs76321/athanor/internal/contract"
)

// ContractLedger is the Task Contract surface. A nil ledger answers 503.
type ContractLedger interface {
	Create(ctx context.Context, c contract.Contract) (contract.Contract, error)
	Get(ctx context.Context, id string) (contract.Contract, error)
	List(ctx context.Context, projectID string, limit int) ([]contract.Contract, error)
	Approve(ctx context.Context, id, scope, note string) (contract.Contract, error)
	Reject(ctx context.Context, id, scope, note string) (contract.Contract, error)
	Events(ctx context.Context, id string) ([]contract.Event, error)
}

// SetContracts wires the Task Contract ledger.
func (a *API) SetContracts(l ContractLedger) { a.contracts = l }

func (a *API) handleContractCreate(w http.ResponseWriter, r *http.Request) {
	if a.contracts == nil {
		writeError(w, http.StatusServiceUnavailable, "task contracts are not wired on this daemon")
		return
	}
	var c contract.Contract
	if !decodeBodyStrict(w, r, &c) {
		return
	}
	created, err := a.contracts.Create(r.Context(), c)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (a *API) handleContracts(w http.ResponseWriter, r *http.Request) {
	if a.contracts == nil {
		writeError(w, http.StatusServiceUnavailable, "task contracts are not wired on this daemon")
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	list, err := a.contracts.List(r.Context(), strings.TrimSpace(r.URL.Query().Get("project")), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"contracts": list})
}

func (a *API) handleContractGet(w http.ResponseWriter, r *http.Request) {
	if a.contracts == nil {
		writeError(w, http.StatusServiceUnavailable, "task contracts are not wired on this daemon")
		return
	}
	id := r.PathValue("id")
	c, err := a.contracts.Get(r.Context(), id)
	if err != nil {
		writeError(w, contractStatus(err), err.Error())
		return
	}
	events, _ := a.contracts.Events(r.Context(), id)
	writeJSON(w, http.StatusOK, map[string]any{
		"contract": c,
		"pending":  c.PendingScopes(),
		"events":   events,
	})
}

func (a *API) handleContractDecision(w http.ResponseWriter, r *http.Request, approve bool) {
	if a.contracts == nil {
		writeError(w, http.StatusServiceUnavailable, "task contracts are not wired on this daemon")
		return
	}
	var req struct {
		Scope string `json:"scope"`
		Note  string `json:"note"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Scope) == "" {
		writeError(w, http.StatusBadRequest, "scope is required")
		return
	}
	id := r.PathValue("id")
	var (
		c   contract.Contract
		err error
	)
	if approve {
		c, err = a.contracts.Approve(r.Context(), id, req.Scope, req.Note)
	} else {
		c, err = a.contracts.Reject(r.Context(), id, req.Scope, req.Note)
	}
	if err != nil {
		writeError(w, contractStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"contract": c,
		"pending":  c.PendingScopes(),
	})
}

func (a *API) handleContractApprove(w http.ResponseWriter, r *http.Request) {
	a.handleContractDecision(w, r, true)
}

func (a *API) handleContractReject(w http.ResponseWriter, r *http.Request) {
	a.handleContractDecision(w, r, false)
}

func contractStatus(err error) int {
	if err == nil {
		return http.StatusOK
	}
	switch {
	case strings.Contains(err.Error(), "not found"):
		return http.StatusNotFound
	case strings.Contains(err.Error(), "not part of this contract"),
		strings.Contains(err.Error(), "must be"),
		strings.Contains(err.Error(), "is required"),
		strings.Contains(err.Error(), "unsafe"),
		strings.Contains(err.Error(), "duplicate"):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}
