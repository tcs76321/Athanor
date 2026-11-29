package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/tcs76321/athanor/internal/recipe"
)

type recipeProposeRequest struct {
	Manifest recipe.Manifest `json:"manifest"`
	Evidence json.RawMessage `json:"evidence"`
	Review   recipe.Review   `json:"review"`
}

type recipeDecisionRequest struct {
	Stage        string `json:"stage"`
	Decision     string `json:"decision"`
	Scope        string `json:"scope"`
	ProjectID    string `json:"project_id"`
	EvidenceHash string `json:"evidence_hash"`
	ReviewHash   string `json:"review_hash"`
	Note         string `json:"note"`
}

type recipeBuildRequest struct {
	SBOM   string `json:"sbom"`
	Digest string `json:"digest"`
}

type recipeRevokeRequest struct {
	Reason string `json:"reason"`
}

func (a *API) handleRecipes(w http.ResponseWriter, r *http.Request) {
	if a.recipes == nil {
		writeError(w, http.StatusServiceUnavailable, "recipe ledger is not wired on this daemon")
		return
	}
	status := recipe.Status(strings.TrimSpace(r.URL.Query().Get("status")))
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	list, err := a.recipes.List(r.Context(), status, limit)
	if err != nil {
		writeError(w, recipeHTTPStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recipes": list})
}

func (a *API) handleRecipePropose(w http.ResponseWriter, r *http.Request) {
	if a.recipes == nil {
		writeError(w, http.StatusServiceUnavailable, "recipe ledger is not wired on this daemon")
		return
	}
	var req recipeProposeRequest
	if !decodeBody(w, r, &req) {
		return
	}
	var evidence any
	if len(req.Evidence) > 0 {
		evidence = req.Evidence
	}
	rec, err := a.recipes.Propose(r.Context(), req.Manifest, evidence, req.Review)
	if err != nil {
		writeError(w, recipeHTTPStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (a *API) handleRecipeGet(w http.ResponseWriter, r *http.Request) {
	if a.recipes == nil {
		writeError(w, http.StatusServiceUnavailable, "recipe ledger is not wired on this daemon")
		return
	}
	id, version := r.PathValue("id"), r.PathValue("version")
	rec, err := a.recipes.Get(r.Context(), id, version)
	if err != nil {
		writeError(w, recipeHTTPStatus(err), err.Error())
		return
	}
	consents, _ := a.recipes.Consents(r.Context(), id, version)
	events, _ := a.recipes.Events(r.Context(), id, version)
	writeJSON(w, http.StatusOK, map[string]any{
		"recipe": rec, "consents": consents, "events": events,
	})
}

func (a *API) handleRecipePlan(w http.ResponseWriter, r *http.Request) {
	if a.recipes == nil {
		writeError(w, http.StatusServiceUnavailable, "recipe ledger is not wired on this daemon")
		return
	}
	rec, err := a.recipes.Get(r.Context(), r.PathValue("id"), r.PathValue("version"))
	if err != nil {
		writeError(w, recipeHTTPStatus(err), err.Error())
		return
	}
	plan, err := recipe.ForgePlan(rec.Manifest)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (a *API) handleRecipeDecision(w http.ResponseWriter, r *http.Request) {
	if a.recipes == nil {
		writeError(w, http.StatusServiceUnavailable, "recipe ledger is not wired on this daemon")
		return
	}
	var req recipeDecisionRequest
	if !decodeBody(w, r, &req) {
		return
	}
	c := recipe.Consent{
		RecipeID: r.PathValue("id"), Version: r.PathValue("version"),
		Stage:        recipe.Stage(strings.TrimSpace(req.Stage)),
		Decision:     recipe.Decision(strings.TrimSpace(req.Decision)),
		Scope:        recipe.ConsentScope(strings.TrimSpace(req.Scope)),
		ProjectID:    strings.TrimSpace(req.ProjectID),
		EvidenceHash: strings.TrimSpace(req.EvidenceHash),
		ReviewHash:   strings.TrimSpace(req.ReviewHash),
		Note:         strings.TrimSpace(req.Note),
	}
	var (
		rec recipe.Record
		err error
	)
	switch c.Decision {
	case recipe.DecisionRejected:
		rec, err = a.recipes.Reject(r.Context(), c.RecipeID, c.Version, c)
	case recipe.DecisionApproved:
		switch c.Stage {
		case recipe.StageBuild:
			rec, err = a.recipes.ApproveBuild(r.Context(), c.RecipeID, c.Version, c)
		case recipe.StageUse:
			rec, err = a.recipes.ApproveUse(r.Context(), c.RecipeID, c.Version, c)
		default:
			writeError(w, http.StatusBadRequest, "stage must be build or use")
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "decision must be approved or rejected")
		return
	}
	if err != nil {
		writeError(w, recipeHTTPStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (a *API) handleRecipeBuild(w http.ResponseWriter, r *http.Request) {
	if a.recipes == nil {
		writeError(w, http.StatusServiceUnavailable, "recipe ledger is not wired on this daemon")
		return
	}
	var req recipeBuildRequest
	if !decodeBody(w, r, &req) {
		return
	}
	rec, err := a.recipes.RecordBuild(r.Context(), r.PathValue("id"), r.PathValue("version"), req.SBOM, req.Digest)
	if err != nil {
		writeError(w, recipeHTTPStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (a *API) handleRecipeForge(w http.ResponseWriter, r *http.Request) {
	if a.recipeForge == nil {
		writeError(w, http.StatusServiceUnavailable,
			"forge builder is not configured; the recipe cannot be built on this daemon")
		return
	}
	rec, err := a.recipeForge.Build(r.Context(), r.PathValue("id"), r.PathValue("version"))
	if err != nil {
		writeError(w, recipeHTTPStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (a *API) handleRecipeRevoke(w http.ResponseWriter, r *http.Request) {
	if a.recipes == nil {
		writeError(w, http.StatusServiceUnavailable, "recipe ledger is not wired on this daemon")
		return
	}
	var req recipeRevokeRequest
	if !decodeBody(w, r, &req) {
		return
	}
	rec, err := a.recipes.Revoke(r.Context(), r.PathValue("id"), r.PathValue("version"), strings.TrimSpace(req.Reason))
	if err != nil {
		writeError(w, recipeHTTPStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

type projectRecipePinRequest struct {
	RecipeID string `json:"recipe_id"`
	Version  string `json:"version"`
}

func (a *API) handleProjectRecipe(w http.ResponseWriter, r *http.Request) {
	if a.recipes == nil {
		writeError(w, http.StatusServiceUnavailable, "recipe ledger is not wired on this daemon")
		return
	}
	pin, ok, err := a.recipes.Pinned(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, recipeHTTPStatus(err), err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "no recipe is pinned to this project")
		return
	}
	writeJSON(w, http.StatusOK, pin)
}

func (a *API) handleProjectRecipePin(w http.ResponseWriter, r *http.Request) {
	if a.recipes == nil {
		writeError(w, http.StatusServiceUnavailable, "recipe ledger is not wired on this daemon")
		return
	}
	var req projectRecipePinRequest
	if !decodeBody(w, r, &req) {
		return
	}
	pin, err := a.recipes.Pin(r.Context(), r.PathValue("id"),
		strings.TrimSpace(req.RecipeID), strings.TrimSpace(req.Version))
	if err != nil {
		writeError(w, recipeHTTPStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, pin)
}

func (a *API) handleProjectRecipeUnpin(w http.ResponseWriter, r *http.Request) {
	if a.recipes == nil {
		writeError(w, http.StatusServiceUnavailable, "recipe ledger is not wired on this daemon")
		return
	}
	if err := a.recipes.Unpin(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, recipeHTTPStatus(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func recipeHTTPStatus(err error) int {
	switch {
	case errors.Is(err, recipe.ErrNotFound):
		return http.StatusNotFound
	default:
		return http.StatusBadRequest
	}
}
