package api

import (
	"net/http"
	"strconv"

	"github.com/tcs76321/athanor/internal/experiment"
)

// handleExperiments serves GET /experiments?limit=N: the ADR-0150 arm ledger
// and its per-arm summary. The route is read-only; shadow execution records
// runs through the future durable-step runner, not this surface.
func (a *API) handleExperiments(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	runs, err := experiment.NewRepo(a.db).List(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"runs": runs,
		"arms": experiment.Summarize(runs),
	})
}
