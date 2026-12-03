package ui

import (
	"context"
	"net/http"

	"github.com/tcs76321/athanor/internal/environment"
)

// EnvironmentSetup prepares a project's dependency environment.
type EnvironmentSetup interface {
	Setup(ctx context.Context, projectID string) (environment.Spec, error)
}

// SetEnvironmentSetup wires the setup action after the proxy socket exists.
func (u *UI) SetEnvironmentSetup(s EnvironmentSetup) { u.deps.Setup = s }

func (u *UI) handleProjectSetup(w http.ResponseWriter, r *http.Request) {
	if u.deps.Setup == nil {
		u.fail(w, errEnvironmentUnwired)
		return
	}
	id := r.PathValue("id")
	if _, err := u.deps.Setup.Setup(r.Context(), id); err != nil {
		u.fail(w, err)
		return
	}
	http.Redirect(w, r, "/ui/projects/"+id, http.StatusSeeOther)
}

type envUIError struct{ msg string }

func (e *envUIError) Error() string { return e.msg }

var errEnvironmentUnwired = &envUIError{"environment setup is not wired on this daemon"}
