package api

import (
	"context"
	"net/http"

	"github.com/tcs76321/athanor/internal/environment"
)

// EnvironmentSetup prepares a project's dependency environment.
type EnvironmentSetup interface {
	Setup(ctx context.Context, projectID string) (environment.Spec, error)
}

// SetEnvironmentSetup wires the setup pod. A nil service answers 503.
func (a *API) SetEnvironmentSetup(s EnvironmentSetup) { a.setup = s }

func (a *API) handleProjectSetup(w http.ResponseWriter, r *http.Request) {
	if a.setup == nil {
		writeError(w, http.StatusServiceUnavailable, "environment setup is not wired on this daemon")
		return
	}
	spec, err := a.setup.Setup(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"language":     spec.Language,
		"manager":      spec.Manager,
		"files":        spec.Files,
		"install":      spec.Install,
		"test_command": spec.TestCommand,
		"ready":        true,
	})
}
