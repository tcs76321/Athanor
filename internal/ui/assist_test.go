package ui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/assist"
	"github.com/tcs76321/athanor/internal/config"
)

type fakeAssist struct {
	gotField, gotText, gotMode string
	result                     assist.Result
	err                        error
}

func (f *fakeAssist) Refine(ctx context.Context, field, text, mode string) (assist.Result, error) {
	f.gotField, f.gotText, f.gotMode = field, text, mode
	return f.result, f.err
}

func TestAssistRejectsUninstalledModel(t *testing.T) {
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_, _ = io.WriteString(w, `{"models":[{"name":"granite4.2:3b","size":1,"details":{"family":"granite"}}]}`)
		case "/api/show":
			_, _ = io.WriteString(w, `{"model_info":{}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ollama.Close)
	fa := &fakeAssist{result: assist.Result{Text: "No publishing.", Field: "project.limit", Mode: "check"}}
	u := New(Deps{Assist: fa, Config: &config.Config{Inference: config.Inference{OllamaURL: ollama.URL}}})
	mux := http.NewServeMux()
	u.Register(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	post := func(model string) *http.Response {
		body := strings.NewReader(`{"field":"project.limit","text":"No publishing","mode":"check","model":"` + model + `"}`)
		resp, err := http.Post(ts.URL+"/ui/assist", "application/json", body)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	bad := post("missing:1b")
	defer func() { _ = bad.Body.Close() }()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("uninstalled model status = %d, want 400", bad.StatusCode)
	}
	good := post("granite4.2:3b")
	defer func() { _ = good.Body.Close() }()
	if good.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(good.Body)
		t.Fatalf("installed model status = %d: %s", good.StatusCode, b)
	}
}

func TestAssistHandler(t *testing.T) {
	fa := &fakeAssist{result: assist.Result{
		Text: "A refined goal.", Notes: []string{"clarified the outcome"}, Field: "project.goal", Mode: "improve",
	}}
	u := New(Deps{Assist: fa})
	mux := http.NewServeMux()
	u.Register(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	body := strings.NewReader(`{"field":"project.goal","text":"rough goal"}`)
	resp, err := http.Post(ts.URL+"/ui/assist", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("cache-control = %q", resp.Header.Get("Cache-Control"))
	}
	var got assist.Result
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Text != "A refined goal." {
		t.Fatalf("result = %+v", got)
	}
	if fa.gotField != "project.goal" || fa.gotText != "rough goal" {
		t.Fatalf("assist call = %+v", fa)
	}
}

type contextFakeAssist struct {
	fakeAssist
	gotContext assist.Context
}

func (f *contextFakeAssist) RefineContext(ctx context.Context, field, text, mode string, ac assist.Context) (assist.Result, error) {
	f.gotField, f.gotText, f.gotMode = field, text, mode
	f.gotContext = ac
	return f.result, f.err
}

func TestAssistHandlerPassesFormAndSystemContext(t *testing.T) {
	fa := &contextFakeAssist{fakeAssist: fakeAssist{result: assist.Result{Text: "A refined goal."}}}
	u := New(Deps{Assist: fa, Runtime: "Core Pod", Version: "9.9.9"})
	mux := http.NewServeMux()
	u.Register(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	body := strings.NewReader(`{"field":"project.goal","text":"build a csv parser","context":{"name":"importer","criteria":"pytest passes"},"pass":2,"origin":"csv parser etc","prior_assumptions":["the input is a CSV export"]}`)
	resp, err := http.Post(ts.URL+"/ui/assist", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if fa.gotContext.Fields["name"] != "importer" || fa.gotContext.Fields["criteria"] != "pytest passes" {
		t.Fatalf("context = %+v", fa.gotContext)
	}
	if fa.gotContext.Runtime != "Core Pod" || fa.gotContext.Version != "9.9.9" {
		t.Fatalf("system context = %+v", fa.gotContext)
	}
	if fa.gotContext.Pass != 2 || fa.gotContext.Origin != "csv parser etc" {
		t.Fatalf("refinement pass = %+v, want pass 2 from the telegraphic origin", fa.gotContext)
	}
	if len(fa.gotContext.PriorAssumptions) != 1 || fa.gotContext.PriorAssumptions[0] != "the input is a CSV export" {
		t.Fatalf("prior assumptions = %+v", fa.gotContext.PriorAssumptions)
	}
}

func TestAssistHandlerRejectsBadJSON(t *testing.T) {
	u := New(Deps{Assist: &fakeAssist{}})
	mux := http.NewServeMux()
	u.Register(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	resp, err := http.Post(ts.URL+"/ui/assist", "application/json", strings.NewReader(`{`))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestRefineAssetCarriesPassState(t *testing.T) {
	data, err := assetsFS.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(data)
	for _, want := range []string{
		"pass: nextPass",
		"origin: origin",
		"prior_assumptions: assumptions",
		"Press ✨ again for a deeper pass.",
		"Idealized — text unchanged.",
		"Edit the field to refine again.",
		"refine-model",
		"/ui/assist/models",
	} {
		if !strings.Contains(js, want) {
			t.Errorf("refine asset missing %q", want)
		}
	}
}
