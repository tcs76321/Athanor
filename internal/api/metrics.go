package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/tcs76321/athanor/internal/telemetry"
)

// handleMetrics serves GET /metrics?hours=N: the ADR-0149 cost and quality
// report for terminal jobs in the last N hours (default 24).
func (a *API) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if !a.telemetry {
		writeError(w, http.StatusNotFound, "telemetry is disabled (telemetry.enabled=false)")
		return
	}
	hours := 24
	if h := r.URL.Query().Get("hours"); h != "" {
		if n, err := strconv.Atoi(h); err == nil && n > 0 && n <= 24*30 {
			hours = n
		}
	}
	until := time.Now()
	since := until.Add(-time.Duration(hours) * time.Hour)
	report, err := telemetry.Build(r.Context(), a.db, since, until)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}
