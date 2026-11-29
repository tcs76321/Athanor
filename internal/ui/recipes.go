package ui

import (
	"errors"
	"net/http"
	"strings"

	"github.com/tcs76321/athanor/internal/recipe"
)

func planErrString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

var (
	errRecipesUnwired = errors.New("recipe ledger is not wired")
	errRecipeStage    = errors.New("stage must be build or use")
	errRecipeDecision = errors.New("decision must be approved or rejected")
)

func (u *UI) handleRecipes(w http.ResponseWriter, r *http.Request) {
	if u.deps.Recipes == nil {
		u.render(w, "Recipes", recipesUnavailableBody, nil)
		return
	}
	status := recipe.Status(strings.TrimSpace(r.URL.Query().Get("status")))
	list, err := u.deps.Recipes.List(r.Context(), status, 100)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, "Recipes", recipesBody, map[string]any{
		"Recipes": list,
		"Status":  status,
	})
}

func (u *UI) handleRecipe(w http.ResponseWriter, r *http.Request) {
	u.renderRecipe(w, r, r.PathValue("id"), r.PathValue("version"), "")
}

func (u *UI) renderRecipe(w http.ResponseWriter, r *http.Request, id, version, actionError string) {
	if u.deps.Recipes == nil {
		u.render(w, "Recipe", recipesUnavailableBody, nil)
		return
	}
	rec, err := u.deps.Recipes.Get(r.Context(), id, version)
	if err != nil {
		u.fail(w, err)
		return
	}
	consents, err := u.deps.Recipes.Consents(r.Context(), id, version)
	if err != nil {
		u.fail(w, err)
		return
	}
	events, err := u.deps.Recipes.Events(r.Context(), id, version)
	if err != nil {
		u.fail(w, err)
		return
	}
	plan, planErr := recipe.ForgePlan(rec.Manifest)
	u.render(w, "Recipe "+id+"@"+version, recipeBody, map[string]any{
		"Recipe":      rec,
		"Consents":    consents,
		"Events":      events,
		"Plan":        plan,
		"PlanError":   planErrString(planErr),
		"ActionError": actionError,
	})
}

func (u *UI) handleRecipeDecision(w http.ResponseWriter, r *http.Request) {
	if u.deps.Recipes == nil {
		u.fail(w, errRecipesUnwired)
		return
	}
	if err := r.ParseForm(); err != nil {
		u.fail(w, err)
		return
	}
	id, version := r.PathValue("id"), r.PathValue("version")
	rec, err := u.deps.Recipes.Get(r.Context(), id, version)
	if err != nil {
		u.fail(w, err)
		return
	}
	c := recipe.Consent{
		RecipeID: id, Version: version,
		Stage:        recipe.Stage(strings.TrimSpace(r.PostFormValue("stage"))),
		Decision:     recipe.Decision(strings.TrimSpace(r.PostFormValue("decision"))),
		Scope:        recipe.ConsentScope(strings.TrimSpace(r.PostFormValue("scope"))),
		ProjectID:    strings.TrimSpace(r.PostFormValue("project_id")),
		EvidenceHash: rec.EvidenceHash,
		ReviewHash:   rec.ReviewHash,
		Note:         strings.TrimSpace(r.PostFormValue("note")),
	}
	if c.Scope == "" {
		c.Scope = recipe.ScopeGlobal
	}
	switch c.Decision {
	case recipe.DecisionRejected:
		_, err = u.deps.Recipes.Reject(r.Context(), id, version, c)
	case recipe.DecisionApproved:
		switch c.Stage {
		case recipe.StageBuild:
			_, err = u.deps.Recipes.ApproveBuild(r.Context(), id, version, c)
		case recipe.StageUse:
			_, err = u.deps.Recipes.ApproveUse(r.Context(), id, version, c)
		default:
			err = errRecipeStage
		}
	default:
		err = errRecipeDecision
	}
	if err != nil {
		u.renderRecipe(w, r, id, version, err.Error())
		return
	}
	http.Redirect(w, r, "/ui/recipes/"+id+"/"+version, http.StatusSeeOther)
}

func (u *UI) handleRecipePin(w http.ResponseWriter, r *http.Request) {
	if u.deps.Recipes == nil || u.deps.Projects == nil {
		u.fail(w, errRecipesUnwired)
		return
	}
	if err := r.ParseForm(); err != nil {
		u.fail(w, err)
		return
	}
	id, version := r.PathValue("id"), r.PathValue("version")
	projectID := strings.TrimSpace(r.PostFormValue("project_id"))
	if projectID == "" {
		u.renderRecipe(w, r, id, version, "A project id is required.")
		return
	}
	if _, err := u.deps.Projects.Get(r.Context(), projectID); err != nil {
		u.renderRecipe(w, r, id, version, "Project not found: "+projectID)
		return
	}
	if _, err := u.deps.Recipes.Pin(r.Context(), projectID, id, version); err != nil {
		u.renderRecipe(w, r, id, version, err.Error())
		return
	}
	http.Redirect(w, r, "/ui/projects/"+projectID, http.StatusSeeOther)
}

func (u *UI) handleRecipeRevoke(w http.ResponseWriter, r *http.Request) {
	if u.deps.Recipes == nil {
		u.fail(w, errRecipesUnwired)
		return
	}
	if err := r.ParseForm(); err != nil {
		u.fail(w, err)
		return
	}
	id, version := r.PathValue("id"), r.PathValue("version")
	reason := strings.TrimSpace(r.PostFormValue("reason"))
	if reason == "" {
		u.renderRecipe(w, r, id, version, "A revoke reason is required.")
		return
	}
	if _, err := u.deps.Recipes.Revoke(r.Context(), id, version, reason); err != nil {
		u.renderRecipe(w, r, id, version, err.Error())
		return
	}
	http.Redirect(w, r, "/ui/recipes/"+id+"/"+version, http.StatusSeeOther)
}
