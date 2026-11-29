package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/recipe"
)

type fakeRecipes struct {
	last recipe.Consent
	rec  recipe.Record
}

func (f *fakeRecipes) Propose(ctx context.Context, m recipe.Manifest, evidence any, review recipe.Review) (recipe.Record, error) {
	f.rec = recipe.Record{ID: m.ID, Version: m.Version, Technology: m.Technology, Status: recipe.StatusProposed,
		Manifest: m, EvidenceHash: "e", ReviewHash: "r"}
	return f.rec, nil
}
func (f *fakeRecipes) Get(ctx context.Context, id, version string) (recipe.Record, error) {
	return f.rec, nil
}
func (f *fakeRecipes) List(ctx context.Context, status recipe.Status, limit int) ([]recipe.Record, error) {
	return []recipe.Record{f.rec}, nil
}
func (f *fakeRecipes) Consents(ctx context.Context, id, version string) ([]recipe.Consent, error) {
	return []recipe.Consent{f.last}, nil
}
func (f *fakeRecipes) Events(ctx context.Context, id, version string) ([]recipe.Event, error) {
	return []recipe.Event{{RecipeID: id, Version: version, Event: "proposed"}}, nil
}
func (f *fakeRecipes) ApproveBuild(ctx context.Context, id, version string, c recipe.Consent) (recipe.Record, error) {
	f.last = c
	f.rec.Status = recipe.StatusBuildApproved
	return f.rec, nil
}
func (f *fakeRecipes) ApproveUse(ctx context.Context, id, version string, c recipe.Consent) (recipe.Record, error) {
	f.last = c
	f.rec.Status = recipe.StatusApproved
	return f.rec, nil
}
func (f *fakeRecipes) Reject(ctx context.Context, id, version string, c recipe.Consent) (recipe.Record, error) {
	f.last = c
	f.rec.Status = recipe.StatusRejected
	return f.rec, nil
}
func (f *fakeRecipes) Revoke(ctx context.Context, id, version, reason string) (recipe.Record, error) {
	f.rec.Status = recipe.StatusRevoked
	return f.rec, nil
}
func (f *fakeRecipes) RecordBuild(ctx context.Context, id, version, sbom, digest string) (recipe.Record, error) {
	f.rec.Status = recipe.StatusBuilt
	f.rec.Digest = digest
	return f.rec, nil
}
func (f *fakeRecipes) Pin(ctx context.Context, projectID, id, version string) (recipe.Pin, error) {
	return recipe.Pin{ProjectID: projectID, RecipeID: id, Version: version, Image: "ghcr.io/x", Digest: "sha256:x"}, nil
}
func (f *fakeRecipes) Unpin(ctx context.Context, projectID string) error { return nil }
func (f *fakeRecipes) Pinned(ctx context.Context, projectID string) (recipe.Pin, bool, error) {
	return recipe.Pin{ProjectID: projectID, RecipeID: "python-base", Version: "3.12.7"}, true, nil
}

type fakeForge struct{ rec recipe.Record }

func (f *fakeForge) Build(ctx context.Context, id, version string) (recipe.Record, error) {
	f.rec = recipe.Record{ID: id, Version: version, Status: recipe.StatusBuilt, Digest: "sha256:x"}
	return f.rec, nil
}

func TestRecipeForgeRoute(t *testing.T) {
	fake := &fakeForge{}
	a := &API{recipeForge: fake}
	mux := http.NewServeMux()
	a.Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/recipes/python-base/3.12.7/forge", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "built") {
		t.Fatalf("forge: %d %s", rec.Code, rec.Body.String())
	}
}

func TestRecipeForgeUnwired(t *testing.T) {
	a := &API{}
	mux := http.NewServeMux()
	a.Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/recipes/python-base/3.12.7/forge", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("forge unwired: %d", rec.Code)
	}
}

func TestRecipeRoutes(t *testing.T) {
	fake := &fakeRecipes{}
	a := &API{recipes: fake}
	mux := http.NewServeMux()
	a.Register(mux)

	body := `{"manifest":{"id":"python-base","version":"3.12.7","technology":"python","base":"python:3.12@sha256:x","image":"ghcr.io/athanor/python","sources":[{"url":"https://python.org/x","sha256":"x"}],"install":{"method":"pip","packages":[{"name":"pytest","version":"8.3.3","source":"https://pypi.org/x"}]},"commands":{"test":["pytest"]}},"review":{"verdict":"recommend","confidence":0.8,"citations":["https://python.org/x"],"evidence_hash":"e"}}`
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/recipes", strings.NewReader(body)))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "python-base") {
		t.Fatalf("propose: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/recipes?status=proposed", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"recipes"`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/recipes/python-base/3.12.7", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"events"`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/recipes/python-base/3.12.7/plan", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pip install") {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body.String())
	}

	dec := `{"stage":"build","decision":"approved","scope":"global","evidence_hash":"e","review_hash":"r"}`
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/recipes/python-base/3.12.7/decision", strings.NewReader(dec)))
	if rec.Code != http.StatusOK || fake.last.Stage != recipe.StageBuild {
		t.Fatalf("decision: %d %s last=%+v", rec.Code, rec.Body.String(), fake.last)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/recipes/python-base/3.12.7/build", strings.NewReader(`{"sbom":"{}","digest":"sha256:x"}`)))
	if rec.Code != http.StatusOK || fake.rec.Status != recipe.StatusBuilt {
		t.Fatalf("build: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/recipes/python-base/3.12.7/revoke", strings.NewReader(`{"reason":"cve"}`)))
	if rec.Code != http.StatusOK || fake.rec.Status != recipe.StatusRevoked {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body.String())
	}

	var raw map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &raw)
}
