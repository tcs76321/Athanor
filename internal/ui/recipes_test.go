package ui

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/recipe"
)

func TestRecipesPageListsAndApproves(t *testing.T) {
	f := setup(t)
	ledger := recipe.NewStore(f.ui.deps.Store)
	f.ui.deps.Recipes = ledger
	ctx := context.Background()
	m := recipe.Manifest{
		ID: "python-base", Version: "3.12.7", Technology: "python",
		Base:  "python:3.12-slim@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Image: "ghcr.io/athanor/python-base",
		Sources: []recipe.Source{{
			URL: "https://python.org/downloads", SHA256: "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		}},
		Install: recipe.Install{Method: recipe.MethodPIP, Packages: []recipe.Package{{
			Name: "pytest", Version: "8.3.3", Source: "https://pypi.org/project/pytest/",
		}}},
		Commands: map[string][]string{"test": {"pytest", "-q"}},
	}
	rec, err := ledger.Propose(ctx, m, map[string]any{"ok": true}, recipe.Review{
		Verdict: recipe.VerdictRecommend, Confidence: 0.8,
		Citations: []string{"https://python.org/downloads"},
	})
	if err != nil {
		t.Fatal(err)
	}

	status, body := get(t, f.ts.URL+"/ui/recipes")
	if status != http.StatusOK || !strings.Contains(body, "python-base") {
		t.Fatalf("list: %d %s", status, body)
	}
	status, body = get(t, f.ts.URL+"/ui/recipes/python-base/3.12.7")
	if status != http.StatusOK || !strings.Contains(body, "Approve build") {
		t.Fatalf("detail: %d %s", status, body)
	}

	form := url.Values{
		"stage": {"build"}, "decision": {"approved"}, "scope": {"global"},
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.PostForm(f.ts.URL+"/ui/recipes/python-base/3.12.7/decision", form)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("decision status = %d", resp.StatusCode)
	}
	rec, err = ledger.Get(ctx, "python-base", "3.12.7")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != recipe.StatusBuildApproved {
		t.Fatalf("status = %s", rec.Status)
	}
}
