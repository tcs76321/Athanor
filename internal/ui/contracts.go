package ui

import (
	"context"
	"net/http"
	"strings"

	"github.com/tcs76321/athanor/internal/contract"
)

// ContractLedger is the UI's view of the Task Contract store.
type ContractLedger interface {
	List(ctx context.Context, projectID string, limit int) ([]contract.Contract, error)
	LatestForProject(ctx context.Context, projectID string) (contract.Contract, error)
	Get(ctx context.Context, id string) (contract.Contract, error)
	Approve(ctx context.Context, id, scope, note string) (contract.Contract, error)
	Reject(ctx context.Context, id, scope, note string) (contract.Contract, error)
	Events(ctx context.Context, id string) ([]contract.Event, error)
}

func (u *UI) handleContracts(w http.ResponseWriter, r *http.Request) {
	if u.deps.Contracts == nil {
		u.render(w, "Contracts", contractsUnavailableBody, nil)
		return
	}
	projectID := strings.TrimSpace(r.URL.Query().Get("project"))
	list, err := u.deps.Contracts.List(r.Context(), projectID, 100)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, "Contracts", contractsBody, map[string]any{
		"Contracts": list, "ProjectID": projectID,
	})
}

func (u *UI) handleContract(w http.ResponseWriter, r *http.Request) {
	if u.deps.Contracts == nil {
		u.render(w, "Contract", contractsUnavailableBody, nil)
		return
	}
	id := r.PathValue("id")
	c, err := u.deps.Contracts.Get(r.Context(), id)
	if err != nil {
		u.fail(w, err)
		return
	}
	events, err := u.deps.Contracts.Events(r.Context(), id)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, "Contract "+shortContractID(c.ID), contractBody, map[string]any{
		"Contract": c,
		"Pending":  c.PendingScopes(),
		"Approved": approvedContractScopes(c),
		"Events":   events,
	})
}

func (u *UI) handleContractDecision(w http.ResponseWriter, r *http.Request) {
	if u.deps.Contracts == nil {
		u.fail(w, errContractsUnwired)
		return
	}
	if err := r.ParseForm(); err != nil {
		u.fail(w, err)
		return
	}
	scope := strings.TrimSpace(r.FormValue("scope"))
	if scope == "" {
		u.fail(w, errContractScopeRequired)
		return
	}
	note := strings.TrimSpace(r.FormValue("note"))
	id := r.PathValue("id")
	var err error
	if r.FormValue("action") == "reject" {
		_, err = u.deps.Contracts.Reject(r.Context(), id, scope, note)
	} else {
		_, err = u.deps.Contracts.Approve(r.Context(), id, scope, note)
	}
	if err != nil {
		u.fail(w, err)
		return
	}
	http.Redirect(w, r, "/ui/contracts/"+id, http.StatusSeeOther)
}

func approvedContractScopes(c contract.Contract) []string {
	var out []string
	for _, scope := range c.RequiredScopes() {
		if c.Approved(scope) {
			out = append(out, scope)
		}
	}
	return out
}

func shortContractID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}

var (
	errContractsUnwired      = &contractUIError{"task contracts are not wired"}
	errContractScopeRequired = &contractUIError{"approval scope is required"}
)

type contractUIError struct{ msg string }

func (e *contractUIError) Error() string { return e.msg }
