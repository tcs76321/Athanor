package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/tcs76321/athanor/internal/learning"
)

// Learning is the deterministic lesson surface.
type Learning interface {
	List(ctx context.Context, projectID string, limit int) ([]learning.Lesson, error)
	MineProject(ctx context.Context, projectID string) ([]learning.Lesson, error)
}

// SetLearning wires the lesson miner.
func (a *API) SetLearning(l Learning) { a.learning = l }

func (a *API) handleLessons(w http.ResponseWriter, r *http.Request) {
	if a.learning == nil {
		writeError(w, http.StatusServiceUnavailable, "learning is not wired on this daemon")
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	list, err := a.learning.List(r.Context(), strings.TrimSpace(r.URL.Query().Get("project")), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lessons": list})
}

func (a *API) handleLearningMine(w http.ResponseWriter, r *http.Request) {
	if a.learning == nil {
		writeError(w, http.StatusServiceUnavailable, "learning is not wired on this daemon")
		return
	}
	projectID := strings.TrimSpace(r.URL.Query().Get("project"))
	if projectID == "" {
		writeError(w, http.StatusBadRequest, "project is required")
		return
	}
	lessons, err := a.learning.MineProject(r.Context(), projectID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lessons": lessons})
}
